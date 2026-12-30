package deploy

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"github.com/boracomet/gocker/internal/core"
)

// An app can keep a new version from the visitors while the security check finds something urgent in it. The code is
// looked at before it is built and the finished images before anything starts. What is live goes on meanwhile.

const holesShown = 5

// holes gathers what one version is stopped for.
type holes struct {
	strict bool
	found  []core.Text
	failed bool // some of it could not be looked at
}

// wantsCheck tells whether this version is to be checked before it goes live.
func (r *rollout) wantsCheck(ctx context.Context) (bool, error) {
	switch r.d.Trigger {
	case core.TriggerRollback, core.TriggerMove, core.TriggerArrive, core.TriggerTakeover, core.TriggerFollow: // it was live before, or looked at for its app
		return false, nil
	}
	if r.s.o.Urgent == nil || r.d.HolesOK || r.moving() {
		return false, nil
	}
	if r.holes != nil {
		return true, nil
	}
	all, err := r.s.st.Releases(ctx, r.app.ID)
	if err != nil || all[r.app.ID].Holes == core.HolesPass {
		return false, err
	}
	r.holes, r.d.Holes = &holes{strict: all[r.app.ID].Holes == core.HolesStrict}, core.Text{}
	r.say(core.T("Looking for urgent holes before it goes live", "Yayına girmeden önce acil açıklara bakılıyor"))
	return true, nil
}

func (r *rollout) checkCode(ctx context.Context, dir string) error {
	if !r.app.HasCode() {
		return nil
	}
	if wants, err := r.wantsCheck(ctx); err != nil || !wants {
		return err
	}
	return r.check(ctx, core.NewVersion{Dir: dir})
}

func (r *rollout) checkImages(ctx context.Context) error {
	if wants, err := r.wantsCheck(ctx); err != nil || !wants {
		return err
	}
	if r.app.Driver != core.DriverProcess {
		drv, ok := r.drv.(core.Opener)
		if !ok {
			return r.unchecked(ctx, errors.New("the driver cannot open images"))
		}
		images, done, err := drv.Look(ctx, core.InstanceSpec{App: r.app, DeploymentID: r.d.ID, Artifact: r.d.Artifact})
		if err != nil {
			return r.unchecked(ctx, err)
		}
		defer done()
		if err := r.check(ctx, core.NewVersion{Images: images, Open: drv.ReadFile}); err != nil {
			return err
		}
	}
	return r.sumUp()
}

func (r *rollout) check(ctx context.Context, v core.NewVersion) error {
	found, err := r.s.o.Urgent(ctx, r.app, v)
	r.holes.found = append(r.holes.found, found...)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		slog.Warn("a version was not checked before it goes live", "app", r.app.ID, "deployment", r.d.ID, "err", err)
		r.holes.failed = true
	}
	return nil
}

func (r *rollout) unchecked(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	slog.Warn("the images of a version were not checked before it goes live", "app", r.app.ID, "deployment", r.d.ID, "err", err)
	r.holes.failed = true
	return r.sumUp()
}

// sumUp writes down why the version is stopped, if it is.
func (r *rollout) sumUp() error {
	h := r.holes
	if n := len(h.found); n > 0 {
		shown := slices.Clone(h.found[:min(n, holesShown)])
		if n > holesShown {
			shown = append(shown, core.Tf("and %d more", "ve %d tane daha", n-holesShown))
		}
		r.d.Holes = core.Tf("The security check found something urgent (%d): %s.", "Güvenlik kontrolü acil bir şey buldu (%d): %s.", n, core.Join("; ", shown...))
	}
	if h.failed {
		text := core.T("A part of the version could not be checked.", "Sürümün bir kısmı kontrol edilemedi.")
		if h.strict || len(h.found) > 0 {
			r.d.Holes = join(r.d.Holes, text)
		} else {
			r.say(join(text, core.T("It goes on all the same, as the app's settings say.", "Uygulamanın ayarlarında belirlendiği gibi yine de devam ediliyor.")))
		}
	}
	if r.d.Holes.IsZero() {
		r.say(core.T("Nothing urgent was found.", "Acil bir şey bulunmadı."))
		return nil
	}
	r.say(r.d.Holes)
	return nil
}
