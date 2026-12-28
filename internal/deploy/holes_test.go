package deploy

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

// opener is a driver that can show the images of a version before it runs.
type opener struct {
	*fakeDriver
	open, done int
}

func (o *opener) Look(_ context.Context, s core.InstanceSpec) ([]core.Image, func(), error) {
	o.open++
	return []core.Image{{Container: "look", Name: s.Artifact}}, func() { o.done++ }, nil
}

func (o *opener) Images(context.Context, string) ([]core.Image, error) { return nil, nil }

func (o *opener) ReadFile(context.Context, string, string) (core.File, io.ReadCloser, error) {
	return core.File{}, nil, core.ErrNotFound
}

// A version with an urgent hole waits, and what is live goes on. A person can let it go live all the same.
func TestUrgentHoleStopsAVersion(t *testing.T) {
	b := newBench(t)
	drv := &opener{fakeDriver: b.drv}
	b.o.Drivers.Set(core.Place(drv.Name(), ""), drv)
	app := b.addGitApp("one")
	var dirs, images int
	bad, broken := true, false
	b.o.Urgent = func(_ context.Context, a core.App, v core.NewVersion) ([]core.Text, error) {
		if v.Dir != "" {
			if _, err := os.Stat(v.Dir); err != nil || a.ID != app.ID {
				t.Error("the code is not there", err)
			}
			dirs++
		}
		images += len(v.Images)
		if broken {
			return nil, errors.New("no answer")
		}
		if bad && v.Dir != "" {
			return []core.Text{core.T("A key (a.js:3)", "Bir anahtar (a.js:3)")}, nil
		}
		return nil, nil
	}
	first := b.live(app.ID)
	if dirs+images != 0 {
		t.Fatal("it was checked although nobody asked for that")
	}
	b.rule(app.ID, core.Release{Holes: core.HolesStop})

	second := b.push(app.ID)
	if second.Status != core.DeployWaiting || second.WaitsFor != core.WaitsForHoles || !strings.Contains(second.Holes.EN, "(1): A key (a.js:3).") || dirs != 1 || images != 1 || drv.open != 1 || drv.done != 1 {
		t.Fatalf("%+v, %d %d %+v", second, dirs, images, drv)
	}
	if st, _ := b.state(app.ID); st != stateRunning || b.status(first.ID) != core.DeployLive {
		t.Fatalf("the app is %s, its live version %s", st, b.status(first.ID))
	}
	if k := b.notes.kinds(); k[len(k)-1] != core.EventDeployWaiting {
		t.Errorf("nobody was told: %v", k)
	}
	b.thaw(bg)
	d, err := b.Approve(bg, second.ID, "user_1", false, false) // nobody spoke of the holes
	b.must(err)
	if d.Status != core.DeployWaiting || d.WaitsFor != core.WaitsForHoles {
		t.Fatalf("%+v", d)
	}
	d, err = b.Approve(bg, second.ID, "user_1", false, true)
	b.must(err)
	if got := b.wait(d.ID); got.Status != core.DeployLive || !got.HolesOK || dirs != 1 {
		t.Fatalf("%+v, checked %d times", got, dirs)
	}

	// The next one has the hole too, and the one after it is repaired.
	third := b.push(app.ID)
	if third.WaitsFor != core.WaitsForHoles {
		t.Fatalf("%+v", third)
	}
	bad = false
	if d := b.push(app.ID); d.Status != core.DeployLive || !d.Holes.IsZero() {
		t.Fatalf("%+v", d)
	}
	if got := b.status(third.ID); got != core.DeploySuperseded {
		t.Errorf("the older one is %s", got)
	}

	// What cannot be checked goes live, unless the person wants it the other way.
	broken = true
	if d := b.push(app.ID); d.Status != core.DeployLive {
		t.Fatalf("%+v", d)
	}
	b.rule(app.ID, core.Release{Holes: core.HolesStrict})
	if d := b.push(app.ID); d.WaitsFor != core.WaitsForHoles || !strings.Contains(d.Holes.EN, "could not be checked") {
		t.Fatalf("%+v", d)
	}
	back, err := b.Rollback(bg, app.ID, first.ID, "user_2") // for emergencies
	b.must(err)
	if d := b.wait(back.ID); d.Status != core.DeployLive {
		t.Errorf("going back: %s", d.Status)
	}

	// Whoever asked for a version cannot also be the second person who takes the blame.
	b.rule(app.ID, core.Release{Approval: core.ApproveTwo, Holes: core.HolesStrict})
	d = b.ask(core.DeployRequest{AppID: app.ID, UserID: "user_1"})
	if d.WaitsFor != core.WaitsForApproval {
		t.Fatalf("%+v", d)
	}
	d, err = b.Approve(bg, d.ID, "user_2", false, false)
	b.must(err)
	if d.WaitsFor != core.WaitsForHoles {
		t.Fatalf("%+v", d)
	}
	if _, err := b.Approve(bg, d.ID, "user_1", false, true); !errors.Is(err, errOwnVersion) {
		t.Errorf("%v", err)
	}
}
