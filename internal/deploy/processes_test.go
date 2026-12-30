package deploy

import (
	"errors"
	"strings"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

// withProcesses is a bench whose machine can hand on what was built, like the real ones.
func withProcesses(t *testing.T) *bench {
	b, _, _, _ := twoMachines(t)
	b.lookSoon()
	return b
}

// lookSoon has the periodic check answer calls of checkSoon, as Run does.
func (b *bench) lookSoon() {
	b.spawn(func() {
		for {
			select {
			case <-b.base.Done():
				return
			case <-b.soon:
				b.Service.reconcile(b.base)
			}
		}
	})
}

// shop is an app of a repository that has a live version and one process.
func (b *bench) shop(cmd string) (app, worker core.App) {
	b.t.Helper()
	app = b.addGitApp("shop")
	b.must(b.st.SetEnv(bg, app.ID, []core.EnvVar{{Key: "DB", Value: "main"}, {Key: "MODE", Value: "pages"}}))
	b.live(app.ID)
	return app, b.process(app, cmd)
}

func (b *bench) process(app core.App, cmd string) core.App {
	b.t.Helper()
	app, err := b.st.App(bg, app.ID)
	b.must(err)
	made, d, err := b.newProcess(bg, &core.Principal{UserID: "user_1"}, app, processBody{Name: "worker", RunCmd: cmd})
	b.must(err)
	if d != nil {
		b.wait(d.ID)
	}
	return made
}

// version returns the live version of an app.
func (b *bench) version(appID string) core.Deployment {
	b.t.Helper()
	a, err := b.st.App(bg, appID)
	b.must(err)
	d, err := b.st.Deployment(bg, a.CurrentID)
	b.must(err)
	return d
}

func (b *bench) same(app, worker core.App) bool {
	a, _ := b.st.App(bg, app.ID)
	w, _ := b.st.App(bg, worker.ID)
	same, err := b.sameVersion(bg, w, a)
	return err == nil && same
}

func TestProcessesRunTheVersionOfTheirApp(t *testing.T) {
	b := withProcesses(t)
	app, worker := b.shop("node worker.js")
	first := b.version(worker.ID)
	if !b.same(app, worker) || first.Trigger != core.TriggerFollow || worker.Name != app.Name+" worker" || worker.Web || worker.Port != 0 {
		t.Fatalf("%+v %+v", worker, first)
	}
	b.must(b.st.SetEnv(bg, worker.ID, []core.EnvVar{{Key: "MODE", Value: "queue"}}))
	b.must(b.st.SetConfigFiles(bg, app.ID, []core.ConfigFile{{Path: "/etc/app.ini", Content: "a=1"}}))

	next := b.live(app.ID)
	d := b.version(worker.ID)
	if d.Artifact != next.Artifact || d.Artifact == first.Artifact || d.CommitSHA != next.CommitSHA {
		t.Fatalf("%+v, want that of %+v", d, next)
	}
	if n := strings.Count(b.drv.history(), "build"); n != 2 {
		t.Errorf("built %d times: %s", n, b.drv.history())
	}
	b.drv.with(func() {
		s := b.drv.specs[d.InstanceID]
		if s.App.RunCmd != "node worker.js" || s.MadeFor != app.ID || value(s.Env, "DB") != "main" || value(s.Env, "MODE") != "queue" || len(s.Files) != 1 {
			t.Errorf("%+v", s)
		}
	})

	// Going back takes the process along.
	old := b.version(app.ID)
	b.live(app.ID)
	back, err := b.Rollback(bg, app.ID, old.ID, "user_1")
	b.must(err)
	if back := b.wait(back.ID); back.Status != core.DeployLive || b.version(worker.ID).Artifact != old.Artifact {
		t.Errorf("%+v", back)
	}
}

func TestABrokenProcessKeepsTheOldVersion(t *testing.T) {
	b := withProcesses(t)
	app, worker := b.shop("node worker.js")
	clock := b.process(app, "node clock.js")
	before := b.version(app.ID)
	b.drv.with(func() {
		works := b.drv.behave
		b.drv.behave = func(s core.InstanceSpec, i *core.Instance) error {
			if s.App.ID == clock.ID && s.Artifact != before.Artifact {
				return errors.New("no such file")
			}
			return works(s, i)
		}
	})
	d := b.wait(b.deploy(app.ID).ID)
	if d.Status != core.DeployFailed || !strings.Contains(d.Error.EN, clock.Name) {
		t.Fatalf("%+v", d)
	}
	if b.version(app.ID).ID != before.ID {
		t.Error("the app went on without its process")
	}
	b.until("the worker to come back", func() bool { return b.same(app, worker) && b.same(app, clock) })
	b.until("the failed version to go", func() bool {
		for _, id := range b.drv.ids() {
			gone := true
			b.drv.with(func() { gone = b.drv.specs[id].DeploymentID != d.ID })
			if !gone {
				return false
			}
		}
		return true
	})
}

func TestProcessesStopAndStartWithTheirApp(t *testing.T) {
	b := withProcesses(t)
	app, worker := b.shop("node worker.js")
	alone := b.process(app, "node clock.js")
	b.must(b.Stop(bg, alone.ID))
	desired := func(id string) string { a, _ := b.st.App(bg, id); return a.Desired }

	b.must(b.Stop(bg, app.ID))
	b.until("the worker to stop", func() bool { a, _ := b.st.App(bg, worker.ID); return a.StoppedWith })
	if err := b.Start(bg, worker.ID); !errors.Is(err, errAppStopped) {
		t.Error(err)
	}
	b.must(b.Start(bg, app.ID))
	b.until("the worker to start", func() bool { return desired(worker.ID) == core.StateRunning })
	if desired(alone.ID) != core.StateStopped {
		t.Error("a process that somebody had stopped was started")
	}

	// One that missed a version gets it when it starts.
	b.live(app.ID)
	if b.same(app, alone) {
		t.Error("a stopped process got the new version")
	}
	b.must(b.Start(bg, alone.ID))
	b.until("the stopped process to catch up", func() bool { return b.same(app, alone) && desired(alone.ID) == core.StateRunning })

	b.must(b.Delete(bg, app, true))
	if apps, err := b.st.Apps(bg); err != nil || len(apps) != 0 {
		t.Errorf("%v %+v", err, apps)
	}
}

// A look that comes while another one is at work must not get lost: the next one by the clock is seconds away.
func TestALookAtProcessesIsNotLost(t *testing.T) {
	b, _, _, _ := twoMachines(t)
	app, _ := b.shop("node worker.js")
	apps := []core.App{app, {ID: "gone", Follows: app.ID}}
	for len(b.soon) > 0 {
		<-b.soon
	}
	b.aligning.Store(true)
	b.align(apps)
	if len(b.soon) > 0 || !b.realign.Load() {
		t.Fatal("the look was not kept for later")
	}
	b.aligning.Store(false)
	b.align(apps) // it covers the one before
	b.wg.Wait()
	if b.realign.Load() || b.aligning.Load() {
		t.Error("it still waits for a look")
	}
	for range 50 { // side by side, some come while one is at work
		b.align(apps)
	}
	b.wg.Wait()
	if b.realign.Load() || b.aligning.Load() {
		t.Error("a look got lost")
	}
}

func TestWhatOnlyTheAppDecides(t *testing.T) {
	b := withProcesses(t)
	app, worker := b.shop("node worker.js")
	refused := func(what string, err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", what, err, want)
		}
	}
	p := &core.Principal{UserID: "user_1"}
	_, _, err := b.newProcess(bg, p, worker, processBody{Name: "x", RunCmd: "x"})
	refused("a process of a process", err, errIsProcess)
	_, _, err = b.newProcess(bg, p, app, processBody{Name: "x"})
	refused("no command", err, errProcessCommand)
	_, err = b.Deploy(bg, core.DeployRequest{AppID: worker.ID, Trigger: core.TriggerPush})
	refused("a push", err, errIsProcess)
	_, err = b.Rollback(bg, worker.ID, b.version(worker.ID).ID, "user_1")
	refused("going back", err, errIsProcess)
	_, err = b.duplicate(bg, p, worker, copyBody{Name: "x"})
	refused("a copy", err, errIsProcess)
	refused("previews", mayPreview(worker), errIsProcess)
	refused("a hook", b.checkHook(worker), errIsProcess)
	port, cmd := 80, "node other.js"
	_, _, err = b.saveApp(bg, p, worker.ID, patchBody{Port: &port})
	refused("a port", err, errIsProcess)

	// Its own command is its own, and publishing it takes that over without a build.
	_, again, err := b.saveApp(bg, p, worker.ID, patchBody{RunCmd: &cmd})
	b.must(err)
	d := b.live(worker.ID)
	b.drv.with(func() {
		if !again || b.drv.specs[d.InstanceID].App.RunCmd != cmd {
			t.Errorf("%v %+v", again, b.drv.specs[d.InstanceID].App)
		}
	})
	if n := strings.Count(b.drv.history(), "build"); n != 1 {
		t.Errorf("built %d times", n)
	}
}

func TestAProcessOnAnotherServer(t *testing.T) {
	b, here, there, _ := twoMachines(t)
	b.lookSoon()
	app, worker := b.shop("node worker.js")
	if d := b.move(worker.ID, "srv_far"); d.Status != core.DeployLive {
		t.Fatalf("%+v", d)
	}
	next := b.live(app.ID)
	d := b.version(worker.ID)
	if d.ServerID != "srv_far" || d.Artifact != next.Artifact || builds(there) != 0 || builds(here) != 2 {
		t.Errorf("%+v; %s", d, there.history())
	}
}

func TestAProcessComesWithTheFirstVersion(t *testing.T) {
	b := withProcesses(t)
	app := b.addGitApp("shop")
	worker := b.process(app, "node worker.js")
	if _, err := b.Deploy(bg, core.DeployRequest{AppID: worker.ID}); !errors.Is(err, errAppNew) {
		t.Error(err)
	}
	b.live(app.ID)
	if !b.same(app, worker) {
		t.Error("the process did not come along")
	}
}

func TestAFaultOnlyEndsItsOwnDeployment(t *testing.T) {
	b := newBench(t)
	app := b.addGitApp("shop")
	before := b.live(app.ID)
	var works func(core.InstanceSpec, *core.Instance) error
	b.drv.with(func() {
		works = b.drv.behave
		b.drv.behave = func(core.InstanceSpec, *core.Instance) error { panic("a fault in the driver") }
	})
	if d := b.wait(b.deploy(app.ID).ID); d.Status != core.DeployFailed || b.version(app.ID).ID != before.ID {
		t.Fatalf("%+v", d)
	}
	b.drv.with(func() { b.drv.behave = works })
	b.live(app.ID)
}
