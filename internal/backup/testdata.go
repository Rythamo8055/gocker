package backup

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
)

// Tests are worth more with real data, but real data is about real people. So a database for tests can be filled from
// the last backup of another one, and commands of the person run on it right after that, to take out or replace what
// nobody should see. The live database is not even asked. When the commands fail, the test database gets back what it
// held before; when that fails too, it is stopped.

const maxClean = 64 << 10

// testData says where a test database gets its data from.
type testData struct {
	From    string    `json:"from"`    // the app whose backups are used
	SQL     string    `json:"sql"`     // what runs afterwards
	AsIs    bool      `json:"asIs"`    // somebody said that nothing in it has to be taken out
	Nightly bool      `json:"nightly"` // again with every new backup
	By      string    `json:"by"`      // the person who wanted it
	Backup  string    `json:"backup"`  // the one it was filled from last
	At      int64     `json:"at"`      // when
	Error   core.Text `json:"error"`   // why the last time did not work
	Raw     bool      `json:"raw"`     // the data is in, and the commands have not run to their end
}

var (
	errNoSource = core.Bad("from", "no_source", core.T(
		"Choose a database of the same kind that has a backup.",
		"Yedeği olan, aynı türde bir veritabanı seçin."))
	errNotForTests = core.Conflict("not_for_tests", core.T(
		"Only PostgreSQL, MySQL and MariaDB can be filled with data for tests.",
		"Yalnızca PostgreSQL, MySQL ve MariaDB test verisiyle doldurulabilir."))
	errIsSource = core.Conflict("is_source", core.T(
		"Another test database gets its data from this one, so it is no test database itself.",
		"Başka bir test veritabanı verisini buradan alıyor; bu yüzden bu, bir test veritabanı olamaz."))
	errNoClean = core.Bad("sql", "no_commands", core.T(
		"Write the commands that take personal data out, or say that there is none.",
		"Kişisel verileri çıkaran komutları yazın ya da böyle bir veri olmadığını belirtin."))
	errCleanLong = core.Bad("sql", "too_long", core.T("These commands are too long.", "Bu komutlar fazla uzun."))

	textCleanUndone = core.T("Your commands stopped with an error, so the test database has what it held before.",
		"Komutlarınız hata verip durdu; test veritabanında önceki verileri duruyor.")
	textCleanStopped = core.T("Your commands did not run to their end, so personal data may be in the test database. It was stopped. Fill it again or delete it.",
		"Komutlarınız sonuna kadar çalışmadı, bu yüzden test veritabanında kişisel veri olabilir. Veritabanı durduruldu. Yeniden doldurun ya da silin.")
)

// tests returns all test databases, by app.
func (s *Service) tests(ctx context.Context) (map[string]testData, error) {
	rows, err := s.st.DB.QueryContext(ctx, `SELECT key, value FROM settings WHERE key LIKE ? || '%'`, settingTest)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]testData{}
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return nil, err
		}
		var t testData
		if err := json.Unmarshal([]byte(raw), &t); err != nil {
			return nil, err
		}
		out[strings.TrimPrefix(key, settingTest)] = t
	}
	return out, rows.Err()
}

func (s *Service) getTestData(c *gin.Context) {
	ctx, p := c.Request.Context(), httpx.User(c)
	app, err := s.managed(ctx, p, c.Query("app"))
	var all []core.App
	var have map[string]testData
	if err == nil {
		all, err = s.st.Apps(ctx)
	}
	if err == nil {
		have, err = s.tests(ctx)
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	engine, sources := engineOf(app), []gin.H{}
	if engines[engine].clean != "" && !slices.ContainsFunc(all, func(a core.App) bool { return have[a.ID].From == app.ID }) {
		for _, a := range all {
			if a.ID == app.ID || engineOf(a) != engine || !may(p, a) {
				continue
			}
			if r, ok := s.source(ctx, a.ID); ok {
				sources = append(sources, gin.H{"id": a.ID, "name": a.Name, "at": r.CreatedAt})
			}
		}
	}
	out := gin.H{"sources": sources, "item": nil}
	if t, there := have[app.ID]; there {
		from := ""
		if i := slices.IndexFunc(all, func(a core.App) bool { return a.ID == t.From }); i >= 0 {
			from = all[i].Name
		}
		out["item"] = gin.H{"from": t.From, "fromName": from, "sql": t.SQL, "asIs": t.AsIs, "nightly": t.Nightly, "at": t.At, "error": t.Error, "busy": s.isRestoring(settingTest + app.ID)}
	}
	httpx.OK(c, out)
}

func (s *Service) putTestData(c *gin.Context) {
	var in struct {
		AppID   string `json:"appId"`
		From    string `json:"from"` // "" = no test data any more; what is in the database stays
		SQL     string `json:"sql"`
		AsIs    bool   `json:"asIs"`
		Nightly bool   `json:"nightly"`
	}
	if !httpx.Bind(c, &in) {
		return
	}
	ctx, p := context.WithoutCancel(c.Request.Context()), httpx.User(c)
	app, err := s.managed(ctx, p, in.AppID)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if in.From == "" {
		if err := s.drop(ctx, settingTest+app.ID); err != nil {
			httpx.Fail(c, err)
			return
		}
		s.audit(ctx, p, "backup.testdata", app.ID, map[string]any{"app": app.Name, "on": false})
		httpx.OK(c, nil)
		return
	}
	in.SQL = strings.TrimSpace(in.SQL)
	from, err := s.managed(ctx, p, in.From)
	have, terr := s.tests(ctx)
	var r record
	ok := false
	if err == nil {
		r, ok = s.source(ctx, from.ID)
	}
	switch {
	case terr != nil:
		err = terr
	case engines[engineOf(app)].clean == "":
		err = errNotForTests
	case slices.ContainsFunc(slices.Collect(maps.Values(have)), func(t testData) bool { return t.From == app.ID }):
		err = errIsSource
	case errors.Is(err, core.ErrNotFound), err == nil && (from.ID == app.ID || engineOf(from) != engineOf(app) || !ok):
		err = errNoSource
	case err != nil:
	case in.SQL == "" && !in.AsIs:
		err = errNoClean
	case len(in.SQL) > maxClean:
		err = errCleanLong
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if !s.tryTake() {
		httpx.Fail(c, errBusy)
		return
	}
	t := testData{From: from.ID, SQL: in.SQL, AsIs: in.AsIs, Nightly: in.Nightly, By: p.UserID, At: have[app.ID].At}
	if err := s.keep(ctx, settingTest+app.ID, t); err != nil {
		s.give()
		httpx.Fail(c, err)
		return
	}
	if !s.workOn(settingTest+app.ID, func(ctx context.Context) { s.fillTest(ctx, app, t, r) }) {
		httpx.Fail(c, errClosing)
		return
	}
	s.audit(ctx, p, "backup.testdata", app.ID, map[string]any{"app": app.Name, "from": from.Name, "on": true})
	httpx.OK(c, nil)
}

// renewTests fills the test databases whose source has a newer backup.
func (s *Service) renewTests(ctx context.Context) {
	all, err := s.tests(ctx)
	if err != nil {
		logIf("test databases not read", err)
		return
	}
	for id, t := range all {
		r, ok := s.source(ctx, t.From)
		if !t.Nightly || !ok || r.ID == t.Backup || ctx.Err() != nil {
			continue
		}
		app, err := s.st.App(ctx, id)
		if err != nil || app.Desired != core.StateRunning {
			continue // it is filled when somebody uses it again
		}
		if s.take(ctx) != nil {
			return
		}
		func() {
			defer s.give()
			defer s.hold(r.ID)()
			s.fillTest(ctx, app, t, r)
		}()
	}
}

// lockUncleaned stops test databases in which Gocker ended before the commands did.
func (s *Service) lockUncleaned(ctx context.Context) {
	all, err := s.tests(ctx)
	logIf("test databases not read", err)
	for id, t := range all {
		if !t.Raw {
			continue
		}
		app, err := s.st.App(ctx, id)
		if err != nil {
			continue
		}
		if err := s.lockTest(ctx, app); err != nil {
			logIf("test database not stopped", err, "app", id) // the next start of Gocker tries again
		} else {
			t.Raw = false
		}
		s.endFill(ctx, app, t, errNotLoaded, textCleanStopped)
	}
}

func (s *Service) lockTest(ctx context.Context, app core.App) error {
	err := s.o.Deployer.Stop(ctx, app.ID)
	if hasCode(err, "not_deployed") {
		return nil
	}
	return err
}

// fillTest loads the backup r into app and runs the commands. Whoever calls it has the slot.
func (s *Service) fillTest(ctx context.Context, app core.App, t testData, r record) {
	t.Backup = r.ID // whatever happens, the same one is not tried again and again
	err := func() error {
		f, err := s.openBackup(r)
		if err != nil {
			return err
		}
		defer f.Close()
		m, err := s.verify(ctx, f, r, app)
		if err != nil {
			return err
		}
		if m.Version != dumpVersion {
			return errNoSource
		}
		d, err := s.serverOf(ctx, app)
		if errors.Is(err, errNoDump) {
			return errStartApp
		}
		if err != nil {
			return err
		}
		t.Raw = t.SQL != ""
		if err := s.keep(ctx, settingTest+app.ID, t); err != nil {
			return err
		}
		before := s.lastSafety(ctx, app.ID)
		if err := s.restoreDump(ctx, f, m, app, r.ID, t.By); err != nil {
			t.Raw = false
			if errors.Is(err, errNotLoaded) && !strings.Contains(messageOf(err).EN, textUndone.EN) { // part of it may be there
				return core.Conflict("commands_failed", textCleanStopped).With(errors.Join(err, s.lockTest(ctx, app)))
			}
			return err
		}
		if t.SQL == "" {
			return nil
		}
		ctx := context.WithoutCancel(ctx) // from here on it is finished or undone
		clean, _, stop := s.stalling(ctx)
		defer stop()
		text := t.SQL + "\n"
		err = d.run(clean, d.clean, []string{"GOCKER_SIZE=" + strconv.Itoa(len(text))}, strings.NewReader(text), nil)
		if err == nil {
			t.Raw = false
			return nil
		}
		slog.Error("backup: the commands for test data failed", "app", app.ID, "err", err)
		if safety := s.lastSafety(ctx, app.ID); safety != nil && (before == nil || safety.ID != before.ID) {
			old, undo := s.openBackup(*safety)
			if undo == nil {
				undo = s.load(ctx, d, old)
				old.Close()
			}
			if undo == nil {
				t.Raw = false
				return core.Conflict("commands_failed", textCleanUndone).With(err)
			}
			err = errors.Join(err, undo)
		}
		t.Raw = false
		return core.Conflict("commands_failed", textCleanStopped).With(errors.Join(err, s.lockTest(ctx, app)))
	}()
	ctx = context.WithoutCancel(ctx)
	logIf("old entries not removed", s.tidy(ctx, kindApp, app.ID), "app", app.ID)
	what := core.Text{}
	if err != nil {
		what = messageOf(err)
	}
	s.endFill(ctx, app, t, err, what)
}

// source is the newest backup of an app that holds its data as it was, and not what a restore replaced.
func (s *Service) source(ctx context.Context, appID string) (record, bool) {
	all, err := s.records(ctx, `WHERE kind=? AND app_id=? AND status='done' ORDER BY rowid DESC`, kindApp, appID)
	logIf("backups not read", err)
	i := slices.IndexFunc(all, func(r record) bool { return !r.safety() })
	if i < 0 {
		return record{}, false
	}
	return all[i], true
}

// lastSafety is the newest copy that was made before data was replaced, nil when there is none.
func (s *Service) lastSafety(ctx context.Context, appID string) *record {
	all, err := s.records(ctx, `WHERE kind=? AND app_id=? AND status='done' ORDER BY rowid DESC`, kindApp, appID)
	logIf("backups not read", err)
	for _, r := range all {
		if r.safety() {
			return &r
		}
	}
	return nil
}

// endFill writes down how it went and tells people when it did not work.
func (s *Service) endFill(ctx context.Context, app core.App, t testData, err error, what core.Text) {
	now, there := testData{}, false
	if there, _ = s.st.Setting(ctx, settingTest+app.ID, &now); !there {
		return // switched off meanwhile
	}
	if t.Error = what; err == nil {
		t.At = core.Now()
	}
	logIf("result not saved", s.keep(ctx, settingTest+app.ID, t), "app", app.ID)
	if err != nil {
		slog.Error("backup: test data not renewed", "app", app.ID, "err", err)
		s.notify(ctx, core.Event{Severity: core.SeverityWarning, AppID: app.ID, Body: what,
			Title: core.Tf("%s got no new test data", "%s yeni test verisi alamadı", app.Name)})
	}
}
