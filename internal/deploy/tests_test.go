package deploy

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

type fakeTests struct {
	mu   sync.Mutex
	word string
	err  error
}

func (f *fakeTests) TestsOf(context.Context, string, string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.word, f.err
}

func (f *fakeTests) CheckTests(context.Context, string) error { return nil }

func (f *fakeTests) say(word string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.word, f.err = word, err
}

func TestVersionWaitsForTheTests(t *testing.T) {
	b, git := newBench(t), &fakeTests{}
	b.o.Tests = git
	app := b.addGitApp("one")
	first := b.live(app.ID)
	b.rule(app.ID, core.Release{Tests: true})
	now := time.Now()
	set := b.clock(now)
	push := func() core.Deployment {
		now = time.Now() // a version is as old as the real clock says
		set(now)
		return b.ask(core.DeployRequest{AppID: app.ID, Trigger: core.TriggerPush, CommitSHA: "abc"})
	}
	later := func(d time.Duration) { now = now.Add(d); set(now) }
	stays := func(id, what string) {
		t.Helper()
		b.thaw(bg)
		b.wg.Wait()
		if got := b.status(id); got != core.DeployWaiting || b.status(first.ID) != core.DeployLive {
			t.Fatalf("%s: it is %s and the one before %s", what, got, b.status(first.ID))
		}
	}
	goes := func(id, what string) {
		t.Helper()
		b.thaw(bg)
		b.until(what, func() bool { return b.status(id) == core.DeployLive })
	}

	d := push()
	if d.Status != core.DeployWaiting || d.WaitsFor != core.WaitsForTests {
		t.Fatalf("%+v", d)
	}
	stays(d.ID, "no test has begun yet")
	git.say(core.TestsRunning, nil)
	later(time.Hour)
	stays(d.ID, "they are running")
	git.say("", errors.New("away"))
	later(time.Minute)
	stays(d.ID, "the Git server does not answer")
	told := len(b.notes.kinds())
	git.say(core.TestsBad, nil)
	later(time.Minute)
	stays(d.ID, "one failed")
	later(time.Minute)
	stays(d.ID, "one failed, again")
	if k := b.notes.kinds(); len(k) != told+1 || k[told] != core.EventDeployFailed || b.said.of(d.ID) != core.TestsBad {
		t.Errorf("people heard %v", k[told:])
	}
	git.say(core.TestsGood, nil)
	later(time.Minute)
	builds := b.builds()
	goes(d.ID, "the version to go live after its tests")
	if b.builds() != builds {
		t.Error("it was built again")
	}
	first = d

	// Tests that are done when the version is ready, a commit without any, and somebody who does not want to wait.
	if d = push(); d.Status != core.DeployLive {
		t.Fatalf("its tests are done, and it is %s", d.Status)
	}
	first = d
	git.say(core.TestsNone, nil)
	d = push()
	stays(d.ID, "they may still begin")
	later(testsStart + time.Second)
	goes(d.ID, "the version without tests to go live")
	first = d
	git.say(core.TestsRunning, nil)
	d = push()
	stays(d.ID, "they are running")
	_, err := b.Approve(bg, d.ID, "user_1", false, false)
	b.must(err)
	b.until("the version to go live without the tests", func() bool { return b.status(d.ID) == core.DeployLive })
	first = d
	if d = b.ask(core.DeployRequest{AppID: app.ID, Trigger: core.TriggerManual, UserID: "user_1"}); d.Status != core.DeployLive {
		t.Errorf("a person published it, and it is %s", d.Status)
	}
	first = d

	// Somebody has to agree as well, and after a day nobody waits any more.
	b.rule(app.ID, core.Release{Tests: true, Approval: core.ApproveOne})
	git.say(core.TestsGood, nil)
	if d = push(); d.WaitsFor != core.WaitsForApproval {
		t.Errorf("%+v", d)
	}
	b.rule(app.ID, core.Release{Tests: true})
	git.say(core.TestsRunning, nil)
	d = push()
	later(testsEnd + time.Minute)
	b.thaw(bg)
	b.until("the version to be given up", func() bool { return b.status(d.ID) == core.DeployCanceled })
}

func TestWaitingForTestsNeedsARepository(t *testing.T) {
	w := newWeb(t)
	w.o.Tests = &fakeTests{}
	image, code := w.addApp(nil, nil, nil), w.addGitApp("a")
	if _, code, _ := w.call("owner", "PATCH", "/apps/"+image.ID+"/release", `{"tests":true}`); code != "no_commit_tests" {
		t.Errorf("%q", code)
	}
	if v := w.ok("owner", "PATCH", "/apps/"+code.ID+"/release", `{"tests":true}`); item(v, "item", "tests") != true || item(v, "item", "git") != true {
		t.Errorf("%v", v)
	}
}
