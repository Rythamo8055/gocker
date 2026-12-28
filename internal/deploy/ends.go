package deploy

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
)

// An app that is only for a while, such as a trial for a customer, can have an end. At that time it is stopped, and a day
// later it is deleted with its data. Whoever starts it again in between wants to keep it.

const (
	endGrace = 24 * time.Hour
	endLate  = 2 * time.Hour    // a panel that missed the moment by more than this was off, or came back from an old backup: the day begins anew
	endAgain = 10 * time.Minute // when it did not work
	mostDays = 366
)

var (
	errEndTime = core.Bad("at", "bad_value", core.T(
		"Choose a time in the future, at most a year away.",
		"Gelecekte, en çok bir yıl sonra bir zaman seçin."))
	errNoEnd = core.Conflict("no_end", core.T(
		"This app cannot have an end: it belongs to a change request, or it was started outside Gocker.",
		"Bu uygulamaya bir bitiş verilemez: ya bir değişiklik isteğine ait ya da Gocker dışında başlatılmış."))
)

func (s *Service) putEnd(c *gin.Context) {
	app, p, ok := s.app(c, core.LevelManage)
	if !ok {
		return
	}
	var b struct {
		At int64 `json:"at"` // 0 = never
	}
	if !httpx.Bind(c, &b) {
		return
	}
	now := s.now()
	switch {
	case b.At != 0 && (app.Preview.Of != "" || app.Compose.Project != ""):
		httpx.Fail(c, errNoEnd)
		return
	case b.At != 0 && (b.At <= now.UnixMilli() || b.At > now.AddDate(0, 0, mostDays).UnixMilli()):
		httpx.Fail(c, errEndTime)
		return
	}
	ctx := c.Request.Context()
	err := s.st.SetEnd(ctx, app.ID, b.At, 0)
	if err == nil {
		s.o.Audit.Record(ctx, p, "app.lifetime", "app", app.ID, map[string]any{"name": app.Name, "at": b.At})
		app, err = s.st.App(ctx, app.ID)
	}
	var v AppView
	if err == nil {
		v, err = s.view(ctx, p, app)
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"item": v})
}

// endApps stops and deletes the apps whose time is over. Only one of these runs at a time.
func (s *Service) endApps(apps []core.App) {
	now := s.now()
	var due []string
	for _, a := range apps {
		if a.EndsAt > 0 && now.UnixMilli() >= a.EndsAt && (a.EndsTold == 0 || a.Desired == core.StateRunning || now.UnixMilli() >= a.EndsTold+endGrace.Milliseconds()) {
			due = append(due, a.ID)
		}
	}
	s.mu.Lock()
	begin := len(due) > 0 && !s.ending && !now.Before(s.endNext)
	s.ending = s.ending || begin
	s.mu.Unlock()
	if !begin {
		return
	}
	s.spawn(func() {
		next := now
		for _, id := range due {
			if err := s.endApp(s.base, id); err != nil && !errors.Is(err, core.ErrNotFound) {
				slog.Warn("app whose time is over is still there", "app", id, "err", err)
				next = now.Add(endAgain)
			}
		}
		s.mu.Lock()
		s.ending, s.endNext = false, next
		s.mu.Unlock()
	})
}

// endApp takes the next step with one app. It looks again: somebody may have changed their mind.
func (s *Service) endApp(ctx context.Context, id string) error {
	a, err := s.st.App(ctx, id)
	now := s.now().UnixMilli()
	switch {
	case err != nil:
		return err
	case a.EndsAt == 0 || now < a.EndsAt:
		return nil
	case a.EndsTold != 0 && s.wanted(ctx, a):
		return nil
	case a.EndsTold == 0 || a.Desired != core.StateRunning && now > a.EndsTold+(endGrace+endLate).Milliseconds():
		if err := s.Stop(ctx, id); err != nil && a.CurrentID != "" {
			return err
		}
		s.o.Audit.Record(ctx, nil, "app.stop", "app", id, map[string]any{"name": a.Name, "why": "end"}) // a backup that is running must not start it again
		if err := s.st.SetEnd(ctx, id, a.EndsAt, now); err != nil {
			return err
		}
		s.o.Notify.Notify(ctx, core.Event{Kind: core.EventAppEnds, Severity: core.SeverityWarning, AppID: id, Link: "/apps/" + id,
			Title: core.Tf("The time of %s is over", "%s uygulamasının süresi doldu", a.Name),
			Body: core.T("It was stopped. In a day it is deleted with its data. To keep it, start it again.",
				"Durduruldu. Bir gün sonra verileriyle birlikte silinecek. Kalmasını istiyorsanız yeniden başlatın.")})
		return nil
	case a.Desired == core.StateRunning:
		return s.st.SetEnd(ctx, id, 0, 0)
	case now < a.EndsTold+endGrace.Milliseconds():
		return nil
	}
	_, err = s.deleteIf(ctx, a, true, false, func() bool {
		x, err := s.st.App(ctx, id)
		return err == nil && x.Desired != core.StateRunning && x.EndsAt == a.EndsAt && x.EndsTold == a.EndsTold
	})
	if errors.Is(err, errBusy) {
		return nil // somebody works with it; the next look decides
	}
	if err != nil {
		return err
	}
	s.o.Audit.Record(ctx, nil, "app.delete", "app", id, map[string]any{"name": a.Name, "data": true, "why": "end"})
	s.LookAtChanges() // its previews go too
	s.o.Notify.Notify(ctx, core.Event{Kind: core.EventAppEnds, Severity: core.SeverityInfo, Link: "/apps",
		Title: core.Tf("%s was deleted", "%s silindi", a.Name),
		Body:  core.T("Its time was over a day ago, and nobody started it again.", "Süresi bir gün önce dolmuştu ve kimse onu yeniden başlatmadı.")})
	return nil
}

// wanted reports whether somebody is about to use the app again: a new version is on its way or waits for an approval.
func (s *Service) wanted(ctx context.Context, a core.App) bool {
	l := s.lane(a.ID)
	s.mu.Lock()
	busy := l.running != nil || l.waiting != nil || l.holds > 0
	s.mu.Unlock()
	if busy {
		return true
	}
	ids, err := s.ids(ctx, `SELECT id FROM deployments WHERE app_id=? AND status=?`, a.ID, core.DeployWaiting)
	return err != nil || len(ids) > 0
}
