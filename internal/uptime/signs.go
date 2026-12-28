package uptime

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/prom"
	"github.com/boracomet/gocker/internal/store"
)

// A backup or an import that runs somewhere else ends without a word when it breaks, and nobody notices that it does
// not run any more. So it can call an address of its own when it is done, and Gocker speaks up when the call stays
// away. It is the other end of the sign of life: another Gocker can give its sign here.

const (
	// SignPath is where the addresses that wait for a call begin.
	SignPath = "/hooks/sign/"

	signFailed = "/fail"         // at the end of the address: the job itself says that it went wrong
	signOften  = 5 * time.Second // more calls than this are not written down
	signLate   = time.Minute     // a timer that comes later than this slept with the machine
	maxSigns   = 100
)

type sign struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Every     int       `json:"every"` // seconds between two calls
	Grace     int       `json:"grace"` // seconds a call may be late
	Enabled   bool      `json:"enabled"`
	Status    string    `json:"status"` // new = nobody has called since it is on
	Since     int64     `json:"since"`  // of that status
	Error     core.Text `json:"-"`
	LastAt    int64     `json:"lastAt"` // the last call that said all is well
	DueAt     int64     `json:"dueAt"`  // the latest moment for the next one, 0 = nobody has called yet
	CreatedAt int64     `json:"createdAt"`
}

const signCols = `id, name, every, grace, enabled, status, since, error, last_at, due_at, created_at`

func scanSign(row interface{ Scan(...any) error }) (x sign, err error) {
	var why string
	err = row.Scan(&x.ID, &x.Name, &x.Every, &x.Grace, &x.Enabled, &x.Status, &x.Since, &why, &x.LastAt, &x.DueAt, &x.CreatedAt)
	if err == nil {
		x.Error, err = core.ReadText(why)
	}
	return x, err
}

func (s *Service) signs(ctx context.Context) ([]sign, error) {
	rows, err := s.st.DB.QueryContext(ctx, `SELECT `+signCols+` FROM signs ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []sign{}
	for rows.Next() {
		x, err := scanSign(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Service) oneSign(ctx context.Context, id string) (sign, error) {
	x, err := scanSign(s.st.DB.QueryRowContext(ctx, `SELECT `+signCols+` FROM signs WHERE id=?`, id))
	return x, store.NotFound(err)
}

func (x sign) next(from time.Time) int64 {
	return from.Add(time.Duration(x.Every+x.Grace) * time.Second).UnixMilli()
}

func (s *Service) pokeSigns() {
	select {
	case s.signSoon <- struct{}{}:
	default:
	}
}

// runSigns waits for the moment at which the next call is overdue. Without such a moment it does nothing at all.
func (s *Service) runSigns(ctx context.Context) {
	from := s.now() // before this moment nobody could call, because the panel was not there
	for {
		all, err := s.signs(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Warn("expected calls not read", "err", err)
		}
		wait := s.overdue(ctx, all, &from)
		if err != nil {
			wait = time.Minute
		}
		var t *time.Timer
		var over <-chan time.Time
		if wait > 0 {
			t = time.NewTimer(wait)
			over = t.C
		}
		planned := s.now().Add(wait).UnixMilli() // by the clock on the wall: the other one stands still while the machine sleeps
		select {
		case <-ctx.Done():
		case <-s.signSoon:
		case <-over:
		}
		if t != nil {
			t.Stop()
		}
		if ctx.Err() != nil {
			return
		}
		if wait > 0 && s.now().UnixMilli()-planned > signLate.Milliseconds() {
			from = s.now()
		}
	}
}

// overdue tells about every call that stayed away, and returns how long nothing has to be done; 0 = until somebody
// calls or changes something. from moves when this machine turns out to be offline.
func (s *Service) overdue(ctx context.Context, all []sign, from *time.Time) time.Duration {
	wait := time.Duration(0)
	soon := func(d time.Duration) {
		if d = min(max(d, 200*time.Millisecond), time.Hour); wait == 0 || d < wait {
			wait = d
		}
	}
	for _, x := range all {
		if !x.Enabled || x.DueAt == 0 || x.Status == statusDown {
			continue
		}
		due := max(x.DueAt, from.Add(time.Duration(x.Grace)*time.Second).UnixMilli())
		if left := due - s.now().UnixMilli(); left > 0 {
			soon(time.Duration(left) * time.Millisecond)
			continue
		}
		if s.offline(ctx) { // nobody can call then
			*from = s.now()
			soon(time.Minute)
			continue
		}
		if err := s.missed(ctx, x, *from); err != nil && ctx.Err() == nil {
			slog.Warn("missing call not noted", "sign", x.ID, "err", err)
			soon(time.Minute)
		}
	}
	return wait
}

func (s *Service) missed(ctx context.Context, x sign, from time.Time) error {
	why := core.Tf("It was expected by %s, but no call came.", "En geç %s bekleniyordu ama çağrı gelmedi.", time.UnixMilli(x.DueAt).Format("2006-01-02 15:04"))
	if from.UnixMilli() > x.DueAt-int64(x.Grace)*2000 { // the panel came back about when the call was expected
		why = core.Join(" ", why, core.T("The panel itself could not be called for a part of that time, so perhaps it only missed the call.", "Bu sürenin bir kısmında panele de ulaşılamıyordu, yani belki yalnızca çağrı kaçtı."))
	}
	// A call may have come in the meantime.
	return s.failed(ctx, x, why, `AND due_at=?`, x.DueAt)
}

// failed notes that a job is in trouble and tells about it once.
func (s *Service) failed(ctx context.Context, x sign, why core.Text, only string, args ...any) error {
	res, err := s.st.DB.ExecContext(ctx, `UPDATE signs SET status=?, since=?, error=? WHERE id=? AND enabled=1 AND status<>? `+only,
		append([]any{statusDown, s.now().UnixMilli(), why.JSON(), x.ID, statusDown}, args...)...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	s.o.Notify.Notify(ctx, core.Event{Kind: core.EventSiteDown, Severity: core.SeverityCritical, Link: "/sites", Key: x.ID,
		Title: core.Tf("%s did not report in", "%s haber vermedi", x.Name), Body: why})
	return nil
}

var errSigned = core.T("The job itself reported that it went wrong.", "İşin kendisi bir şeylerin ters gittiğini bildirdi.")

// SignHandler serves /hooks/sign/<secret>. A GET counts too, because many programs can do nothing else.
func (s *Service) SignHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, body := http.StatusOK, gin.H{"ok": true}
		if err := s.called(r); err != nil {
			var e *core.Error
			if !errors.As(err, &e) {
				slog.Error("expected call failed", "err", err)
				e = core.Unavailable("busy", core.T("Gocker is busy right now. Please try again in a moment.", "Gocker şu anda meşgul. Lütfen birazdan yeniden deneyin."))
			}
			status, body = e.Status, gin.H{"error": gin.H{"code": e.Code, "message": e.Message}}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	})
}

func (s *Service) called(r *http.Request) error {
	secret, ok := strings.CutPrefix(r.URL.Path, SignPath)
	if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodHead {
		ok = false
	}
	secret, bad := strings.CutSuffix(secret, signFailed)
	if !ok || secret == "" || len(secret) > 100 {
		return core.ErrNotFound
	}
	ctx := context.WithoutCancel(r.Context()) // a script does not always wait for the answer
	for range 5 {                             // again when the state changed while it was read
		x, err := scanSign(s.st.DB.QueryRowContext(ctx, `SELECT `+signCols+` FROM signs WHERE token_hash=?`, signHash(secret)))
		if err != nil {
			return store.NotFound(err)
		}
		if !x.Enabled {
			return nil
		}
		if bad {
			return s.failed(ctx, x, errSigned, "")
		}
		if done, err := s.well(ctx, x); done || err != nil {
			return err
		}
	}
	return errors.New("the state of the job keeps changing")
}

// well notes a call that says all is well. It is not done when the state is no longer the one of x.
func (s *Service) well(ctx context.Context, x sign) (done bool, err error) {
	now, since := s.now().UnixMilli(), x.Since
	if x.Status == statusUp && now >= x.LastAt && now-x.LastAt < signOften.Milliseconds() {
		return true, nil
	}
	if x.Status != statusUp {
		since = now
	}
	res, err := s.st.DB.ExecContext(ctx, `UPDATE signs SET status=?, since=?, error='', last_at=?, due_at=? WHERE id=? AND status=? AND enabled=1`, statusUp, since, now, x.next(s.now()), x.ID, x.Status)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	if x.Status == statusDown {
		s.o.Notify.Notify(ctx, core.Event{Kind: core.EventSiteUp, Severity: core.SeverityInfo, Link: "/sites", Key: x.ID,
			Title: core.Tf("%s reports in again", "%s yeniden haber veriyor", x.Name),
			Body:  core.Tf("It was in trouble for %d minutes.", "%d dakika boyunca sorunluydu.", max(1, (now-x.Since)/60000))})
	}
	s.pokeSigns()
	return true, nil
}

func signHash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

type signView struct {
	sign
	Error string `json:"error"`
}

func (s *Service) signBase() string {
	if s.o.HookBase == nil {
		return ""
	}
	return strings.TrimRight(s.o.HookBase(), "/")
}

func (s *Service) listSigns(c *gin.Context) {
	all, err := s.signs(c.Request.Context())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	items := make([]signView, 0, len(all))
	for _, x := range all {
		items = append(items, signView{x, x.Error.In(httpx.User(c).Locale)})
	}
	httpx.OK(c, gin.H{"items": items, "public": s.signBase() != ""})
}

func readSign(c *gin.Context) (sign, bool) {
	in := struct {
		Name    string `json:"name"`
		Every   int    `json:"every"`
		Grace   int    `json:"grace"`
		Enabled bool   `json:"enabled"`
	}{Every: 24 * 3600, Grace: 3600, Enabled: true}
	if !httpx.Bind(c, &in) {
		return sign{}, false
	}
	x := sign{Name: strings.TrimSpace(in.Name), Every: in.Every, Grace: in.Grace, Enabled: in.Enabled}
	var err error
	switch n := len([]rune(x.Name)); {
	case n == 0:
		err = core.Bad("name", "bad_name", core.T("Give it a name.", "Bir ad verin."))
	case n > 80:
		err = core.Bad("name", "bad_name", core.Tf("Use at most %d characters.", "En fazla %d karakter kullanın.", 80))
	case x.Every < 60 || x.Every > 31*24*3600:
		err = core.Bad("every", "bad_interval", core.T("Choose between 1 minute and 31 days.", "1 dakika ile 31 gün arasında seçin."))
	case x.Grace < 60 || x.Grace > 7*24*3600:
		err = core.Bad("grace", "bad_grace", core.T("Choose between 1 minute and 7 days.", "1 dakika ile 7 gün arasında seçin."))
	}
	if err != nil {
		httpx.Fail(c, err)
		return x, false
	}
	return x, true
}

// showSign answers with the address. Only this answer ever has it.
func (s *Service) showSign(c *gin.Context, id, secret string) {
	x, err := s.oneSign(c.Request.Context(), id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	path, url := SignPath+secret, ""
	if base := s.signBase(); base != "" {
		url = base + path
	}
	httpx.OK(c, gin.H{"item": signView{x, x.Error.In(httpx.User(c).Locale)}, "path": path, "url": url})
}

func (s *Service) createSign(c *gin.Context) {
	x, ok := readSign(c)
	if !ok {
		return
	}
	ctx, secret := c.Request.Context(), core.NewSecret(32)
	x.ID = core.NewID("sgn")
	err := s.st.Tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM signs`).Scan(&n); err != nil {
			return err
		}
		if n >= maxSigns {
			return core.Conflict("too_many_signs", core.Tf("There can be at most %d of them.", "En fazla %d tane olabilir.", maxSigns))
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO signs (id, name, token_hash, every, grace, enabled, created_at) VALUES (?,?,?,?,?,?,?)`, x.ID, x.Name, signHash(secret), x.Every, x.Grace, x.Enabled, core.Now())
		return err
	})
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.o.Audit.Record(ctx, httpx.User(c), "sign.create", "sign", x.ID, map[string]any{"name": x.Name})
	s.showSign(c, x.ID, secret)
}

func (s *Service) updateSign(c *gin.Context) {
	x, ok := readSign(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	var old sign
	err := s.st.Tx(ctx, func(tx *sql.Tx) (err error) {
		if old, err = scanSign(tx.QueryRowContext(ctx, `SELECT `+signCols+` FROM signs WHERE id=?`, c.Param("id"))); err != nil {
			return store.NotFound(err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE signs SET name=?, every=?, grace=?, enabled=? WHERE id=?`, x.Name, x.Every, x.Grace, x.Enabled, old.ID); err != nil {
			return err
		}
		// The time begins again, so that a new rule or the end of a pause is not an alarm at once.
		due := int64(0)
		if old.LastAt > 0 {
			due = x.next(s.now())
		}
		switch {
		case x.Enabled != old.Enabled:
			_, err = tx.ExecContext(ctx, `UPDATE signs SET status=?, since=?, error='', due_at=? WHERE id=?`, statusNew, s.now().UnixMilli(), due, old.ID)
		case old.Status != statusDown && (x.Every != old.Every || x.Grace != old.Grace):
			_, err = tx.ExecContext(ctx, `UPDATE signs SET due_at=? WHERE id=?`, due, old.ID)
		}
		return err
	})
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.o.Audit.Record(ctx, httpx.User(c), "sign.update", "sign", old.ID, map[string]any{"name": x.Name, "enabled": x.Enabled})
	s.pokeSigns()
	httpx.OK(c, nil)
}

// moveSign gives a new address. The one before stops working.
func (s *Service) moveSign(c *gin.Context) {
	ctx, secret := c.Request.Context(), core.NewSecret(32)
	x, err := s.oneSign(ctx, c.Param("id"))
	if err == nil {
		_, err = s.st.DB.ExecContext(ctx, `UPDATE signs SET token_hash=? WHERE id=?`, signHash(secret), x.ID)
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.o.Audit.Record(ctx, httpx.User(c), "sign.address", "sign", x.ID, map[string]any{"name": x.Name})
	s.showSign(c, x.ID, secret)
}

func (s *Service) deleteSign(c *gin.Context) {
	ctx := c.Request.Context()
	x, err := s.oneSign(ctx, c.Param("id"))
	if err == nil {
		_, err = s.st.DB.ExecContext(ctx, `DELETE FROM signs WHERE id=?`, x.ID)
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.o.Audit.Record(ctx, httpx.User(c), "sign.delete", "sign", x.ID, map[string]any{"name": x.Name})
	s.pokeSigns()
	httpx.OK(c, nil)
}

func (s *Service) exportSigns(ctx context.Context, out *prom.Page) error {
	all, err := s.signs(ctx)
	if err != nil {
		return err
	}
	for _, x := range all {
		if !x.Enabled || x.Status == statusNew {
			continue
		}
		up := 1.0
		if x.Status == statusDown {
			up = 0
		}
		out.Gauge("gocker_job_up", "1 while a job elsewhere reports in as expected, 0 when it stays silent or says that it failed.", up, "job", x.Name, "id", x.ID)
		if x.LastAt > 0 {
			out.Gauge("gocker_job_last_report_timestamp_seconds", "When a job elsewhere last reported that all is well.", float64(x.LastAt)/1000, "job", x.Name, "id", x.ID)
		}
	}
	return nil
}
