package metrics

import (
	"testing"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

func TestAdvise(t *testing.T) {
	for _, c := range []struct {
		peak    float64
		limit   int
		want    int
		verdict string
	}{
		{20, 0, 128, "none"}, {100, 0, 192, "none"}, {100, 512, 192, "wide"}, {100, 256, 192, ""}, {100, 383, 192, ""},
		{230, 256, 384, "tight"}, {1000, 1024, 1536, "tight"}, {60, 64, 128, "tight"}, {3000, 16384, 5120, "wide"},
		{126, 128, 192, "tight"}, {900, 1024, 1536, "tight"},
	} {
		if want, verdict := advise(c.peak, c.limit); want != c.want || verdict != c.verdict {
			t.Errorf("%v of %d: %d %q, want %d %q", c.peak, c.limit, want, verdict, c.want, c.verdict)
		}
	}
}

func TestAdviceNeedsMeasurements(t *testing.T) {
	st := testStore(t)
	now := time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC)
	s := New(Options{Store: st})
	s.now = func() time.Time { return now }
	app := core.App{ID: "a", Slug: "a", Name: "a", Source: core.SourceImage, Driver: core.DriverDocker, Copies: 2, MemoryMB: 1024}
	if err := st.CreateApp(t.Context(), app, nil, nil); err != nil {
		t.Fatal(err)
	}
	fill := func(res, rows int, mb uint64) {
		for i := range rows {
			s.save(t.Context(), "a", res, Sample{At: now.Add(-time.Duration(i*res) * time.Second).UnixMilli(), MemUsed: mb << 20})
		}
	}
	fill(900, adviceRows-1, 200)
	if v, err := s.advice(t.Context(), app); err != nil || v.Known {
		t.Fatalf("too early to say anything: %+v %v", v, err)
	}
	fill(900, adviceRows, 200)
	if v, err := s.advice(t.Context(), app); err != nil || v != (advice{Known: true, Days: 14, PeakMB: 100, LimitMB: 1024, WantMB: 192, Verdict: "wide"}) {
		t.Fatalf("%+v %v", v, err)
	}
	fill(60, 1, 1800) // a peak of one minute counts too
	if v, err := s.advice(t.Context(), app); err != nil || v.PeakMB != 900 || v.Verdict != "tight" {
		t.Fatalf("%+v %v", v, err)
	}
	app.CopiesMax = 4
	if v, _ := s.advice(t.Context(), app); v.Known {
		t.Error("the number of copies changes, so nothing is known about one of them")
	}
}
