package deploy

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/gocker/internal/catalog"
	"github.com/boracomet/gocker/internal/core"
)

// renewer is a shelf whose ready-made app comes with nginx:2 now, while an app with stored data runs nginx:1.
type renewer struct {
	*shelf
	a        core.App
	restored []string
}

func newRenewer(t *testing.T) *renewer {
	r := &renewer{shelf: newShelf(t)}
	r.o.Template = func(string) (catalog.Template, bool) { return catalog.Template{ID: "search", Image: "nginx:2"}, true }
	r.o.Restore = func(_ context.Context, id, app, user string) error {
		r.restored = append(r.restored, id+" "+user)
		return nil
	}
	r.a = r.addApp(func(a *core.App) { a.TemplateID = "search" }, nil, []core.Volume{{Name: "data", Path: "/data"}})
	r.live(r.a.ID)
	return r
}

func (r *renewer) ask() (core.Deployment, error) {
	d, err := r.renew(context.Background(), &core.Principal{UserID: "user_1", RoleID: core.RoleOwner}, r.app(r.a), core.DeployRequest{AppID: r.a.ID, UserID: "user_1"})
	if err != nil {
		return core.Deployment{}, err
	}
	out := r.wait(d.ID)
	r.until("the note to go", func() bool { n, err := r.renewal(context.Background(), r.a.ID); return n == nil && err == nil })
	return out, nil
}

// secondFails lets every container of the newer image end with an error.
func (r *renewer) secondFails() {
	r.drv.with(func() {
		r.drv.behave = func(s core.InstanceSpec, _ *core.Instance) error {
			if strings.HasPrefix(s.Artifact, "nginx:2") {
				return errDown
			}
			return nil
		}
	})
}

func TestNewerVersionWithACopyFirst(t *testing.T) {
	r := newRenewer(t)
	r.o.Backup = func(ctx context.Context, app string) (string, error) { // a real one stops the app and starts it again
		if inst := r.app(r.a); inst.Image != "nginx:2" {
			t.Errorf("saved before the newer image was there: %s", inst.Image)
		}
		if !r.isBusy(r.lane(app)) {
			t.Error("others may think that no version is on its way")
		}
		r.saved = append(r.saved, app)
		return "bak_1", errors.Join(r.Stop(ctx, app), r.Start(ctx, app))
	}
	d, err := r.ask()
	r.must(err)
	if d.Status != core.DeployLive || !strings.HasPrefix(d.Artifact, "nginx:2") || len(r.saved) != 1 || len(r.restored) != 0 {
		t.Fatalf("%s %s %v, saved %v, put back %v", d.Status, d.Artifact, d.Error, r.saved, r.restored)
	}
	if _, err := r.ask(); !errors.Is(err, errNothingNewer) {
		t.Errorf("asked again: %v", err)
	}
	// Later versions are not updates and need no copy.
	r.deploy(r.a.ID)
	r.until("the next version", func() bool { return !r.Busy() })
	if len(r.saved) != 1 {
		t.Errorf("saved %d times", len(r.saved))
	}
}

func TestNewerVersionThatDoesNotWorkIsTakenBack(t *testing.T) {
	r := newRenewer(t)
	before := r.app(r.a).CurrentID
	r.secondFails()
	d, err := r.ask()
	r.must(err)
	now := r.app(r.a)
	if d.Status != core.DeployFailed || !strings.Contains(d.Error.EN, textDataReturns.EN) || now.Image != "nginx:1" || now.CurrentID != before {
		t.Fatalf("%s %q, image %s", d.Status, d.Error.EN, now.Image)
	}
	if !slices.Equal(r.restored, []string{"bak_" + r.a.ID + " user_1"}) {
		t.Errorf("put back %q", r.restored)
	}
	r.until("the message", func() bool { return r.told() == 1 }) // it is sent after the note is gone
}

func TestNewerVersionThatNeverStartedLeavesTheData(t *testing.T) {
	r := newRenewer(t)
	r.broken = errors.New("no room for a copy")
	d, err := r.ask()
	r.must(err)
	if d.Status != core.DeployFailed || r.app(r.a).Image != "nginx:1" || len(r.restored) != 0 {
		t.Errorf("without a copy: %s, image %s, put back %v", d.Status, r.app(r.a).Image, r.restored)
	}
	if s, _ := r.state(r.a.ID); s != core.StateRunning {
		t.Errorf("the version from before is %s", s)
	}
}

func TestTakingBackGoesOnAfterARestart(t *testing.T) {
	r := newRenewer(t)
	ctx := context.Background()
	d := r.cutShort(r.app(r.a), core.TriggerManual, core.DeployFailed, nil)
	a := r.app(r.a)
	a.Image = "nginx:2"
	r.must(r.st.UpdateApp(ctx, a))
	r.must(r.keepRenewal(ctx, a.ID, renewal{From: "nginx:1", To: "nginx:2", By: "user_1", Version: d.ID, Backup: "bak_1", Touched: true}))
	r.resumeRenewals(ctx)
	r.until("the data to come back", func() bool { n, _ := r.renewal(ctx, a.ID); return n == nil })
	if r.app(r.a).Image != "nginx:1" || !slices.Equal(r.restored, []string{"bak_1 user_1"}) {
		t.Errorf("image %s, put back %v", r.app(r.a).Image, r.restored)
	}
}
