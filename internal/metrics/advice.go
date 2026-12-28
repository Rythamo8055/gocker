package metrics

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
)

// Nobody knows how much memory an app will need, so limits are guessed once and stay. What was measured since then
// knows better. The advice is only worked out when somebody opens the settings of the app.

const (
	adviceDays = 14
	adviceRows = 3 * 24 * 4 // quarters of an hour the app must have run before anything is said

	adviceSpare = 1.5  // so much more than was ever needed
	adviceNear  = 0.85 // of the limit; from here on it is too tight
)

type advice struct {
	Known   bool   `json:"known"` // it was measured for long enough
	Days    int    `json:"days"`
	PeakMB  int    `json:"peakMb"`  // the most one copy needed
	LimitMB int    `json:"limitMb"` // now, 0 = none
	WantMB  int    `json:"wantMb"`  // what would fit
	Verdict string `json:"verdict"` // "" = nothing to say, "none" = a limit is missing, "wide" or "tight"
}

// roundLimit goes up to a size people would choose themselves.
func roundLimit(mb float64) int {
	step := 64
	switch {
	case mb > 4096:
		step = 1024
	case mb > 1024:
		step = 256
	case mb > 512:
		step = 128
	}
	n := int(mb)
	if float64(n) < mb {
		n++
	}
	return max(128, (n+step-1)/step*step)
}

func advise(peakMB float64, limitMB int) (want int, verdict string) {
	want = roundLimit(peakMB * adviceSpare)
	switch {
	case limitMB == 0:
		return want, "none"
	case peakMB >= adviceNear*float64(limitMB):
		return max(want, roundLimit(float64(limitMB)+1)), "tight"
	case limitMB >= 2*want:
		return want, "wide"
	}
	return want, ""
}

func (s *Service) advice(ctx context.Context, a core.App) (v advice, err error) {
	v = advice{Days: adviceDays, LimitMB: a.MemoryMB}
	// A number of copies that changes says nothing about one of them, and a process has no limit.
	if a.Driver != core.DriverDocker || a.CopiesMax > 0 {
		return v, nil
	}
	from := s.now().AddDate(0, 0, -adviceDays).UnixMilli()
	var rows int
	var long, short float64
	// The averages of a quarter of an hour show two weeks, the single minutes the peaks of the last day.
	if err := s.st.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(mem),0) FROM metrics WHERE app_id=? AND res=900 AND at>=?`, a.ID, from).Scan(&rows, &long); err != nil {
		return v, err
	}
	if err := s.st.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(mem),0) FROM metrics WHERE app_id=? AND res=60 AND at>=?`, a.ID, from).Scan(&short); err != nil {
		return v, err
	}
	peak := max(long, short) / float64(max(1, a.Copies)*(1+len(a.Others()))) / (1 << 20)
	if rows < adviceRows || peak <= 0 {
		return v, nil
	}
	v.Known, v.PeakMB = true, int(peak+0.5)
	v.WantMB, v.Verdict = advise(peak, a.MemoryMB)
	return v, nil
}

func (s *Service) getAdvice(c *gin.Context) {
	a, err := s.st.App(c.Request.Context(), c.Query("app"))
	if err == nil && httpx.User(c).LevelOn(a) < core.LevelView {
		err = core.ErrNotFound
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := s.advice(c.Request.Context(), a)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"item": v})
}
