package deploy

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

// An app can wait until the tests of a commit are done on the Git server. The version is built meanwhile, so that it is
// there at once when they are. What a person publishes does not wait: they can see the tests themselves.

const (
	testsStart = 3 * time.Minute // tests that nobody started by then do not exist
	testsEnd   = 24 * time.Hour  // nobody repeats them after that
	testsAsk   = 20 * time.Second
)

var errTestsSource = core.Conflict("no_commit_tests", core.T(
	"This app does not follow a branch of a Git repository, so there are no tests to wait for.",
	"Bu uygulama bir Git deposunun dalını izlemiyor, bu yüzden beklenecek test yok."))

// answers holds what the Git servers said last about the versions that wait. After a restart they are asked again.
type answers struct {
	mu sync.Mutex
	at map[string]answer
}

type answer struct {
	word string
	when time.Time
}

func (a *answers) of(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.at[id].word
}

func (a *answers) fresh(id string, now time.Time) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	x, ok := a.at[id]
	return x.word, ok && now.Sub(x.when).Abs() < testsAsk
}

func (a *answers) put(id, word string, now time.Time) (was string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, x := range a.at {
		if now.Sub(x.when).Abs() > testsEnd {
			delete(a.at, k)
		}
	}
	if a.at == nil {
		a.at = map[string]answer{}
	}
	was = a.at[id].word
	a.at[id] = answer{word, now}
	return was
}

func (s *Service) checkTests(ctx context.Context, app core.App) error {
	if app.Source != core.SourceGit || app.Follows != "" || s.o.Tests == nil {
		return errTestsSource
	}
	return s.o.Tests.CheckTests(ctx, app.RepoID)
}

// tested tells whether a version need not wait for the tests of its commit any more.
func (s *Service) tested(ctx context.Context, d core.Deployment) bool {
	if d.TestsOK || d.CommitSHA == "" || s.o.Tests == nil || d.Trigger != core.TriggerPush && d.Trigger != core.TriggerPoll {
		return true
	}
	word, ok := s.said.fresh(d.ID, s.now())
	if !ok {
		word = s.askTests(ctx, d)
	}
	return word == core.TestsGood || word == core.TestsNone && s.now().Sub(time.UnixMilli(d.CreatedAt)) >= testsStart
}

// askTests asks the Git server. While it does not answer, the version waits.
func (s *Service) askTests(ctx context.Context, d core.Deployment) string {
	app, err := s.st.App(ctx, d.AppID)
	word := ""
	if err == nil {
		ask, cancel := context.WithTimeout(ctx, testsAsk)
		word, err = s.o.Tests.TestsOf(ask, app.RepoID, d.CommitSHA)
		cancel()
	}
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("tests of a commit not seen", "deployment", d.ID, "err", err)
		}
		word = core.TestsRunning
	}
	if was := s.said.put(d.ID, word, s.now()); word == core.TestsBad && was != word {
		s.o.Notify.Notify(ctx, core.Event{
			Kind: core.EventDeployFailed, Severity: core.SeverityWarning, AppID: app.ID, Link: "/apps/" + app.ID + "/deployments/" + d.ID,
			Title: core.Tf("%s: the tests of version #%d failed", "%s: #%d numaralı sürümün testleri geçmedi", app.Name, d.Number),
			Body: core.T("It does not go live, and what is live stays. When the tests are repeated and pass within a day, it goes live by itself.",
				"Yayına girmiyor, yayındaki sürüm kalıyor. Testler bir gün içinde yinelenip geçerse kendiliğinden yayına girer."),
		})
	}
	return word
}

// lookAtTests asks again about a version that waits, and lets it go on or gives it up.
func (s *Service) lookAtTests(ctx context.Context, d core.Deployment) {
	var err error
	if s.now().Sub(time.UnixMilli(d.CreatedAt)) > testsEnd {
		err = s.dismiss(ctx, s.lane(d.AppID), d.ID)
	} else {
		s.askTests(ctx, d) // without holding the queue of the app
		err = s.thawOne(ctx, d)
	}
	var known *core.Error
	if err != nil && !errors.As(err, &known) {
		slog.Error("version that waits for tests not looked after", "deployment", d.ID, "err", err)
	}
}
