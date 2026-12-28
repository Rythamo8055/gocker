package backup

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/lazyre"
)

// Tests are worth more with real data, but real data is about real people. So a database for tests can be filled from
// the last backup of another one, and commands of the person run on it right after that, to take out or replace what
// nobody should see. The live database is not even asked. When the commands fail, the test database gets back what it
// held before; when that fails too, it is stopped.

const (
	maxClean   = 64 << 10
	cleanLimit = 2 * time.Hour
)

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
	Raw     bool      `json:"raw"`     // the database holds data on which the commands have not run to their end
	Locked  bool      `json:"locked"`  // it was stopped for that; somebody who starts it again does so knowingly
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

	textCleanOpen = core.T("Your commands did not run to their end, so personal data may be in the test database, and it could not be stopped. Gocker tries again every hour. Better stop it yourself now.",
		"Komutlarınız sonuna kadar çalışmadı, bu yüzden test veritabanında kişisel veri olabilir ve veritabanı durdurulamadı. Gocker her saat yeniden dener. En iyisi şimdi kendiniz durdurun.")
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
	if !s.tryTake() { // a fill must find the same settings from its beginning to its end
		httpx.Fail(c, errBusy)
		return
	}
	mine := true
	defer func() {
		if mine {
			s.give()
		}
	}()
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
	old := have[app.ID]
	t := testData{From: from.ID, SQL: in.SQL, AsIs: in.AsIs, Nightly: in.Nightly, By: p.UserID, At: old.At, Raw: old.Raw, Locked: old.Locked}
	if err := s.keep(ctx, settingTest+app.ID, t); err != nil {
		httpx.Fail(c, err)
		return
	}
	mine = false // workOn gives it back
	if !s.workOn(settingTest+app.ID, func(ctx context.Context) { s.fillTest(ctx, app, t, r) }) {
		httpx.Fail(c, errClosing)
		return
	}
	s.audit(ctx, p, "backup.testdata", app.ID, map[string]any{"app": app.Name, "from": from.Name, "on": true})
	httpx.OK(c, nil)
}

// testNow reads the settings again, for a job that had to wait for its turn.
func (s *Service) testNow(ctx context.Context, id string) (t testData, app core.App, ok bool) {
	ok, err := s.st.Setting(ctx, settingTest+id, &t)
	if ok && err == nil {
		app, err = s.st.App(ctx, id)
	}
	return t, app, ok && err == nil
}

// renewTests fills the test databases whose source has a newer backup.
func (s *Service) renewTests(ctx context.Context) {
	all, err := s.tests(ctx)
	if err != nil {
		logIf("test databases not read", err)
		return
	}
	due := func(t testData) (r record, ok bool) {
		r, ok = s.source(ctx, t.From)
		return r, ok && t.Nightly && r.ID != t.Backup
	}
	for id, t := range all {
		if _, ok := due(t); !ok || ctx.Err() != nil {
			continue
		}
		if s.take(ctx) != nil {
			return
		}
		func() {
			defer s.give()
			t, app, ok := s.testNow(ctx, id) // somebody may have changed or ended it meanwhile
			if !ok || app.Desired != core.StateRunning {
				return // it is filled when somebody uses it again
			}
			if r, ok := due(t); ok {
				defer s.hold(r.ID)()
				s.fillTest(ctx, app, t, r)
			}
		}()
	}
}

// lockUncleaned stops test databases in which the commands did not come to their end, and that could not be stopped then.
func (s *Service) lockUncleaned(ctx context.Context) {
	all, err := s.tests(ctx)
	logIf("test databases not read", err)
	for id, t := range all {
		if !t.Raw || t.Locked {
			continue
		}
		if s.take(ctx) != nil {
			return
		}
		func() {
			defer s.give()
			if t, app, ok := s.testNow(ctx, id); ok && t.Raw && !t.Locked {
				s.lockTest(ctx, app, &t, errNotLoaded)
			}
		}()
	}
}

// lockTest stops a database that may hold personal data, and says so.
func (s *Service) lockTest(ctx context.Context, app core.App, t *testData, why error) {
	var err error
	for tries := 1; ; tries++ {
		if err = s.o.Deployer.Stop(ctx, app.ID); err == nil || hasCode(err, "not_deployed") {
			t.Locked = true
			break
		}
		if tries == 3 || !sleep(s.base, s.tm.again) {
			break
		}
	}
	what := textCleanStopped
	if !t.Locked {
		what, why = textCleanOpen, errors.Join(why, err)
	}
	s.endFill(ctx, app, *t, why, what)
}

var sqlFailed = lazyre.New(`<stdin>:(\d+): (?:ERROR|FATAL):\s+(\w{5})\b|ERROR (\d+) \(\w+\) at line (\d+)`)

// cleaned runs the commands. Their messages can quote the data of real people, so only the place and the number of the
// mistake are passed on, not even the log gets more.
func (s *Service) cleaned(ctx context.Context, d *server, sql string) error {
	ctx, cancel := context.WithTimeout(ctx, cleanLimit)
	defer cancel()
	text := sql + "\n"
	err := d.run(ctx, d.clean, []string{"GOCKER_SIZE=" + strconv.Itoa(len(text))}, strings.NewReader(text), nil)
	var ended *scriptError
	if !errors.As(err, &ended) {
		return err
	}
	bare := fmt.Errorf("the commands ended with exit code %d", ended.code)
	m := sqlFailed.FindStringSubmatch(ended.said)
	if m == nil {
		return bare
	}
	return core.Conflict("commands_failed", core.Tf("Line %s: the database answered with error %s.", "Satır %s: veritabanı %s hatasını verdi.", m[1]+m[4], m[2]+m[3])).With(bare)
}

// namesIn lists the databases in a dump. MySQL writes all of them into one file, each behind a line that chooses it.
func namesIn(ctx context.Context, f io.ReadSeeker, m *manifest) (names []string, err error) {
	for _, part := range m.Files {
		if part.Dump != dumpAll && part.Dump != pgRoles {
			names = append(names, part.Dump)
		}
	}
	if len(names) > 0 {
		return names, nil
	}
	_, err = unpackAgain(ctx, f, kindApp, nil, func(part manifestFile, in io.Reader) error {
		if part.Dump != dumpAll {
			return nil
		}
		lines, begins := bufio.NewReaderSize(in, 64<<10), true
		for {
			line, err := lines.ReadSlice('\n')
			if name, is := strings.CutPrefix(string(line[:min(len(line), 300)]), "USE `"); begins && is {
				name, _, _ = strings.Cut(name, "`;")
				names = append(names, strings.ReplaceAll(name, "``", "`"))
			}
			begins = err == nil
			if err == io.EOF {
				return nil
			}
			if err != nil && err != bufio.ErrBufferFull {
				return err
			}
		}
	})
	return names, err
}

// sameName makes sure that the commands see everything that is loaded. They work on one database, so only that one is
// taken from a backup of PostgreSQL. One of MySQL cannot be taken apart.
func (s *Service) sameName(ctx context.Context, d *server, f io.ReadSeeker, m *manifest) (only func(string) bool, err error) {
	var out bytes.Buffer
	if err := d.run(ctx, d.own, nil, nil, &atMost{&out, 1 << 10, errors.New("the name is too long")}); err != nil {
		return nil, err
	}
	own := out.String()
	names, err := namesIn(ctx, f, m)
	if err != nil {
		return nil, err
	}
	held := strings.Join(names, ", ")
	switch {
	case own == "" || !slices.Contains(names, own):
		return nil, core.Conflict("other_name", core.Tf("The data can only go into a database of the same name. Here it is called “%s”, in the backup: %s.",
			"Veriler yalnızca aynı adlı bir veritabanına girebilir. Buradaki adı “%s”, yedektekiler: %s.", own, held))
	case d.names == "" && slices.ContainsFunc(names, func(n string) bool { return n != own }):
		return nil, core.Conflict("several", core.Tf("This backup holds several databases that cannot be taken apart: %s. Your commands would only see “%s”.",
			"Bu yedekte birbirinden ayrılamayan birkaç veritabanı var: %s. Komutlarınız yalnızca “%s” adlı olanı görürdü.", held, own))
	}
	return func(name string) bool { return name == own || name == pgRoles || name == dumpAll }, nil
}

// fillTest loads the backup r into app and runs the commands. Whoever calls it has the slot.
func (s *Service) fillTest(ctx context.Context, app core.App, t testData, r record) {
	t.Backup = r.ID                         // whatever happens, the same one is not tried again and again
	if h, ok := s.o.Deployer.(holder); ok { // no new version before the commands are done
		defer h.Hold(app.ID)()
	}
	how := loadPlan{blind: t.Raw} // data that was never cleaned is not worth a copy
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
		if t.SQL != "" {
			if how.only, err = s.sameName(ctx, d, f, m); err != nil {
				return err
			}
			if err := s.cleaned(ctx, d, ""); err != nil { // the database is not there, so nothing could bring it back
				return err
			}
			note := t
			note.Raw, note.Locked = true, false
			if err := s.keep(ctx, settingTest+app.ID, note); err != nil {
				return err
			}
		}
		if err := s.restoreDump(ctx, f, m, app, r.ID, t.By, &how); err != nil {
			return err
		}
		if t.SQL == "" {
			return nil
		}
		ctx := context.WithoutCancel(ctx) // from here on it is finished or undone
		err = s.cleaned(ctx, d, t.SQL)
		if err == nil {
			return nil
		}
		slog.Error("backup: the commands for test data failed", "app", app.ID, "err", err)
		what := textCleanUndone
		if e := (*core.Error)(nil); errors.As(err, &e) {
			what = join(e.Message, what)
		}
		if how.safety == nil {
			return err
		}
		old, undo := s.openBackup(*how.safety)
		if undo == nil {
			undo = s.load(ctx, d, old, nil)
			old.Close()
		}
		if undo != nil {
			return errors.Join(err, undo)
		}
		how.changed = false
		return core.Conflict("commands_failed", what).With(err)
	}()
	ctx = context.WithoutCancel(ctx)
	logIf("old entries not removed", s.tidy(ctx, kindApp, app.ID), "app", app.ID)
	switch {
	case err == nil:
		t.Raw, t.Locked = false, false
	case how.changed && t.SQL != "":
		t.Raw, t.Locked = true, false
		s.lockTest(ctx, app, &t, err)
		return
	}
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
