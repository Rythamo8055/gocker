package notify

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

func TestWeekInShort(t *testing.T) {
	s, _ := newService(t)
	monday := time.Date(2026, 12, 28, 9, 0, 0, 0, time.Local)
	now := monday
	s.now = func() time.Time { return now }
	s.Disk = func(context.Context) (int, int) { return 71, 40 }
	add := func(q string, args ...any) {
		t.Helper()
		if _, err := s.store.DB.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"blog", "shop"} {
		if err := s.store.CreateApp(t.Context(), core.App{ID: id, Slug: id, Name: id, Source: core.SourceImage, Driver: core.DriverDocker, Image: "x:1", Copies: 1}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	deploy := func(id, app string, n int, status string, ago time.Duration) {
		at := monday.Add(-ago).UnixMilli()
		add(`INSERT INTO deployments (id, app_id, number, status, trigger, created_at, finished_at) VALUES (?,?,?,?,'manual',?,?)`, id, app, n, status, at, at)
	}
	deploy("d1", "blog", 1, core.DeployReplaced, 48*time.Hour)
	deploy("d2", "blog", 2, core.DeployLive, time.Hour)
	deploy("d3", "blog", 3, core.DeployFailed, time.Hour)
	deploy("d4", "shop", 1, core.DeployLive, 9*24*time.Hour)
	add(`UPDATE apps SET current_id='d4' WHERE id='shop'`)
	add(`INSERT INTO app_images (app_id, image, next_at, answered_at, newer_than, done, told) VALUES ('shop','x:1',0,0,'d4','',1)`)
	for i, sev := range []string{core.SeverityWarning, core.SeverityWarning, core.SeverityInfo} {
		title := core.Tf("%s stopped", "%s durdu", "blog")
		if sev == core.SeverityInfo {
			title = core.T("good news", "iyi haber")
		}
		s.file(t.Context(), message{core.NewID("evt"), monday.Add(-time.Duration(i+1) * time.Hour).UnixMilli(), core.Event{Kind: core.EventAppCrashed, Severity: sev, Title: title}}, nil)
	}

	s.tellWeek(t.Context())
	if len(s.queue) != 0 {
		t.Fatal("nobody asked for it")
	}
	if err := s.save(t.Context(), channel{id: "ch_1", kind: "mail", name: "me", events: []string{core.EventWeekly}, enabled: true}); err != nil {
		t.Fatal(err)
	}
	now = monday.Add(-2 * time.Hour) // seven o'clock: last Monday is a week ago
	s.tellWeek(t.Context())
	now = monday
	s.tellWeek(t.Context())
	now = monday.Add(time.Hour)
	s.tellWeek(t.Context())
	if len(s.queue) != 1 {
		t.Fatalf("told %d times", len(s.queue))
	}
	got := (<-s.queue).Event.Body.EN
	want := "New versions that went live:\n• blog × 2\n\nWhat went wrong:\n• blog stopped × 2\n\nNewer images wait for you:\n• shop\n\nThe disk is 71% full. If it goes on like in the last weeks, it will be full in about 40 days."
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	now = monday.Add(7*24*time.Hour + 30*time.Hour) // the machine was off on Monday
	s.tellWeek(t.Context())
	if len(s.queue) != 0 {
		t.Error("told on Tuesday afternoon")
	}
	now = monday.Add(14 * 24 * time.Hour)
	s.tellWeek(t.Context())
	if got := (<-s.queue).Event.Body.TR; !strings.HasPrefix(got, "Yeni bir sürüm yayına girmedi.\n\nGocker aksayan bir şey görmedi.") {
		t.Error(got)
	}
}
