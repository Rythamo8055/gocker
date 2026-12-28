package deploy

import (
	"context"
	"errors"
	"log/slog"

	"github.com/boracomet/gocker/internal/core"
)

// A newer version of a ready-made app may change what the app has stored, and the version before cannot always read
// that any more. So when somebody asks for the newer one, the data is saved right before it starts. When it does not
// work, the image and the data of before come back, and nobody has to know how that is done.

const keyRenewal = "renewal:" // and the ID of the app

// renewal is kept from the request until the newer version is live, or everything is as it was.
type renewal struct {
	From    string `json:"from"` // the image before
	To      string `json:"to"`
	By      string `json:"by"`                // who asked
	Version string `json:"version,omitempty"` // the deployment that saved the data
	Backup  string `json:"backup,omitempty"`  // "" = nothing was stored
	Touched bool   `json:"touched,omitempty"` // the newer version was started with the data
}

func (s *Service) renewal(ctx context.Context, appID string) (*renewal, error) {
	var n renewal
	there, err := s.st.Setting(ctx, keyRenewal+appID, &n)
	if err != nil || !there {
		return nil, err
	}
	return &n, nil
}

func (s *Service) keepRenewal(ctx context.Context, appID string, n renewal) error {
	return s.st.SetSetting(context.WithoutCancel(ctx), keyRenewal+appID, n)
}

func (s *Service) dropRenewal(ctx context.Context, appID string) {
	if _, err := s.st.DB.ExecContext(context.WithoutCancel(ctx), `DELETE FROM settings WHERE key=?`, keyRenewal+appID); err != nil {
		slog.Warn("note about a newer version not removed", "app", appID, "err", err)
	}
}

var errNothingNewer = core.Conflict("nothing_newer", core.T(
	"There is nothing newer for this app right now.", "Bu uygulama için şu anda daha yeni bir şey yok."))

// renew asks for the newer image that the page of an app offers.
func (s *Service) renew(ctx context.Context, p *core.Principal, app core.App, r core.DeployRequest) (*core.Deployment, error) {
	all, err := s.st.ImageNews(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	news := s.newsView(app, all[app.ID])
	if news == nil || !news.Newer && news.Offer == "" {
		return nil, errNothingNewer
	}
	if err := s.closing(app.ID); err != nil { // before anything changes
		return nil, err
	}
	n := renewal{From: app.Image, To: app.Image, By: p.UserID}
	if news.Offer != "" {
		n.To = news.Offer
	}
	if err := s.keepRenewal(ctx, app.ID, n); err != nil {
		return nil, err
	}
	if n.To != n.From {
		if _, _, err := s.saveApp(ctx, p, app.ID, patchBody{Image: &n.To}); err != nil {
			s.dropRenewal(ctx, app.ID)
			return nil, err
		}
	}
	d, err := s.Deploy(ctx, r)
	if err != nil {
		s.imageBack(ctx, app.ID, n)
		s.dropRenewal(ctx, app.ID)
		return nil, err
	}
	if err := s.belongs(ctx, app.ID, d.ID); err != nil {
		slog.Warn("version not written down as the newer one", "app", app.ID, "err", err)
	}
	if now, err := s.st.Deployment(ctx, d.ID); err == nil { // it may have ended before that was written down
		s.renewed(context.WithoutCancel(ctx), now)
	}
	return d, nil
}

// belongs writes down which version is the newer one, unless that version has done so itself.
func (s *Service) belongs(ctx context.Context, appID, version string) error {
	s.renewing.Lock()
	defer s.renewing.Unlock()
	n, err := s.renewal(ctx, appID)
	if err != nil || n == nil || n.Version != "" {
		return err
	}
	n.Version = version
	return s.keepRenewal(ctx, appID, *n)
}

// save copies the data for the version that is about to start. Without a copy it does not start.
func (r *rollout) save(ctx context.Context) error {
	if r.d.Trial || r.moving() {
		return nil
	}
	n, err := r.s.renewal(ctx, r.app.ID)
	if err == nil && n == nil && r.d.Trigger == core.TriggerHook && r.app.Image != "" && !r.app.HasCode() {
		n = &renewal{From: r.app.Image, To: r.app.Image} // nobody looks on, so it has to be as safe as the button
	}
	if err != nil || n == nil || n.To != r.app.Image {
		return err
	}
	n.Version, n.Backup, n.Touched = r.d.ID, "", false
	if r.data && r.app.CurrentID != "" && r.s.o.Backup != nil {
		r.say(core.T("Saving the data first, in case the new version does not work. The app may be away for a moment.",
			"Yeni sürüm çalışmazsa diye önce veriler yedekleniyor. Uygulama kısa bir süre kapalı kalabilir."))
		if n.Backup, err = r.s.copyData(ctx, r.lane, r.app.ID); err != nil {
			return err
		}
		r.say(core.T("The data is saved.", "Veriler yedeklendi."))
	}
	r.s.renewing.Lock()
	defer r.s.renewing.Unlock()
	if err := r.s.keepRenewal(ctx, r.app.ID, *n); err != nil {
		return err
	}
	r.renewal = n
	return nil
}

// copyData makes a backup while a version is on its way: only for that time the app can be stopped and started again.
func (s *Service) copyData(ctx context.Context, l *lane, appID string) (string, error) {
	set := func(on bool) {
		s.mu.Lock()
		l.saving = on
		s.mu.Unlock()
	}
	set(true)
	defer set(false)
	return s.o.Backup(ctx, appID)
}

// touch notes that the newer version gets the data now.
func (r *rollout) touch(ctx context.Context) error {
	if r.renewal == nil || r.renewal.Backup == "" {
		return nil
	}
	r.renewal.Touched = true
	return r.s.keepRenewal(ctx, r.app.ID, *r.renewal)
}

var textDataReturns = core.T("The data from before is being put back.", "Önceki veriler geri yükleniyor.")

// renewed looks at how a newer version ended. The one that is live now needs nothing more; one that did not work is
// taken back.
func (s *Service) renewed(ctx context.Context, d core.Deployment) {
	if d.Status != core.DeployLive && d.Status != core.DeployFailed && d.Status != core.DeployCanceled {
		return // it waits, or another version took its place and carries the note on
	}
	n, err := s.renewal(ctx, d.AppID)
	if err != nil || n == nil || n.Version != d.ID {
		return
	}
	if d.Status == core.DeployLive {
		s.dropRenewal(ctx, d.AppID)
		return
	}
	s.spawn(func() { s.takeBack(s.base, d.AppID, *n) })
}

// takeBack brings the image and the data of before back.
func (s *Service) takeBack(ctx context.Context, appID string, n renewal) {
	s.imageBack(ctx, appID, n)
	if !n.Touched || s.o.Restore == nil {
		s.dropRenewal(ctx, appID)
		return
	}
	err := s.o.Restore(ctx, n.Backup, appID, n.By)
	if ctx.Err() != nil {
		return // the next start goes on
	}
	s.dropRenewal(ctx, appID)
	if err != nil {
		slog.Error("data of before a newer version not put back", "app", appID, "backup", n.Backup, "err", err)
		return // people hear of it from there, with the way to do it by hand
	}
	app, err := s.st.App(ctx, appID)
	if err != nil {
		return
	}
	s.tellNow(ctx, app, nil)
	s.o.Notify.Notify(ctx, core.Event{Kind: core.EventNewerImage, Severity: core.SeverityInfo, AppID: appID, Link: "/apps/" + appID,
		Title: core.Tf("%s is back as it was", "%s eski hâline döndü", app.Name),
		Body: core.T("The newer version did not work, so the version from before runs again, with its data from right before the update. What was stored since then is kept as a backup of its own.",
			"Yeni sürüm çalışmadı. Bu yüzden önceki sürüm, güncellemeden hemen önceki verileriyle yeniden çalışıyor. O andan sonra saklananlar ayrı bir yedek olarak duruyor.")})
}

// imageBack lets the next version start from the image before, unless somebody has chosen another one meanwhile.
func (s *Service) imageBack(ctx context.Context, appID string, n renewal) {
	if n.From == n.To {
		return
	}
	if _, err := s.st.DB.ExecContext(context.WithoutCancel(ctx), `UPDATE apps SET image=? WHERE id=? AND image=?`, n.From, appID, n.To); err != nil {
		slog.Error("image of before not written down again", "app", appID, "err", err)
	}
}

// resumeRenewals goes on where Gocker was stopped while it took a version back.
func (s *Service) resumeRenewals(ctx context.Context) {
	ids, err := s.ids(ctx, `SELECT key FROM settings WHERE key LIKE ?`, keyRenewal+"%")
	if err != nil {
		slog.Warn("notes about newer versions not read", "err", err)
		return
	}
	for _, key := range ids {
		appID := key[len(keyRenewal):]
		n, err := s.renewal(ctx, appID)
		if err != nil || n == nil || n.Version == "" {
			continue // the version was never asked for, or it still waits for its turn
		}
		d, err := s.st.Deployment(ctx, n.Version)
		if errors.Is(err, core.ErrNotFound) {
			s.dropRenewal(ctx, appID)
		} else if err == nil {
			s.renewed(ctx, d)
		}
	}
}
