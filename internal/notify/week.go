package notify

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

// The week in short is one more thing a channel can ask for. Nothing is worked out when no channel does.

const (
	weekLook  = 20 * time.Minute
	weekHour  = 8 // on Monday, by the clock of the machine
	weekLate  = 24 * time.Hour
	weekLines = 8

	settingWeek = "notify.week" // the Monday that was told last
)

// lastMonday returns the newest Monday morning that is over.
func lastMonday(now time.Time) time.Time {
	back := (int(now.Weekday()) + 6) % 7
	at := time.Date(now.Year(), now.Month(), now.Day()-back, weekHour, 0, 0, 0, now.Location())
	if at.After(now) {
		at = at.AddDate(0, 0, -7)
	}
	return at
}

// tellWeek sends the week in short, once, on Monday. A machine that was off that day leaves it out.
func (s *Service) tellWeek(ctx context.Context) {
	now := s.now()
	monday := lastMonday(now)
	if now.Sub(monday) > weekLate || len(s.listeners(ctx, message{Event: core.Event{Kind: core.EventWeekly}})) == 0 {
		return
	}
	var told int64
	_, err := s.store.Setting(ctx, settingWeek, &told)
	if err != nil || told >= monday.UnixMilli() {
		return
	}
	body, err := s.week(ctx, now.AddDate(0, 0, -7).UnixMilli())
	if err == nil {
		err = s.store.SetSetting(ctx, settingWeek, monday.UnixMilli())
	}
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("the week in short was not sent", "err", err)
		}
		return
	}
	s.Notify(ctx, core.Event{Kind: core.EventWeekly, Severity: core.SeverityInfo, Link: "/", Title: core.T("Your week with Gocker", "Gocker'da haftanız"), Body: body})
}

type counted struct {
	what core.Text
	n    int
}

// list writes one thing in each line, with how often it happened.
func list(head core.Text, all []counted) core.Text {
	if len(all) == 0 {
		return core.Text{}
	}
	lines := []core.Text{head}
	for i, c := range all {
		if i == weekLines {
			lines = append(lines, core.Tf("… and %d more", "… ve %d tane daha", len(all)-i))
			break
		}
		line := core.Join("", core.Plain("• "), c.what)
		if c.n > 1 {
			line = core.Join("", line, core.Plain(" × "), core.Tf("%d", "%d", c.n))
		}
		lines = append(lines, line)
	}
	return core.Join("\n", lines...)
}

func (s *Service) week(ctx context.Context, since int64) (core.Text, error) {
	live, err := s.names(ctx, `SELECT a.name, COUNT(*) FROM deployments d JOIN apps a ON a.id = d.app_id
		WHERE d.finished_at >= ? AND d.status IN (?,?) GROUP BY a.id, a.name ORDER BY COUNT(*) DESC, a.name`, since, core.DeployLive, core.DeployReplaced)
	if err != nil {
		return core.Text{}, err
	}
	newer, err := s.names(ctx, `SELECT a.name, 1 FROM app_images i JOIN apps a ON a.id = i.app_id
		WHERE i.image = a.image AND i.newer_than <> '' AND i.newer_than = a.current_id ORDER BY a.name`)
	if err != nil {
		return core.Text{}, err
	}
	bad, err := s.troubles(ctx, since)
	if err != nil {
		return core.Text{}, err
	}
	published := list(core.T("New versions that went live:", "Yayına giren yeni sürümler:"), live)
	if published.IsZero() {
		published = core.T("No new version went live.", "Yeni bir sürüm yayına girmedi.")
	}
	wrong := list(core.T("What went wrong:", "Aksayanlar:"), bad)
	if wrong.IsZero() {
		wrong = core.T("Gocker saw nothing go wrong.", "Gocker aksayan bir şey görmedi.")
	}
	var disk core.Text
	if s.Disk != nil {
		switch percent, days := s.Disk(ctx); {
		case percent > 0 && days > 0:
			disk = core.Tf("The disk is %d%% full. If it goes on like in the last weeks, it will be full in about %d days.",
				"Diskin %%%d kadarı dolu. Son haftalardaki gibi giderse yaklaşık %d gün içinde dolacak.", percent, days)
		case percent > 0:
			disk = core.Tf("The disk is %d%% full.", "Diskin %%%d kadarı dolu.", percent)
		}
	}
	return core.Join("\n\n", published, wrong, list(core.T("Newer images wait for you:", "Daha yeni imajı sizi bekleyen uygulamalar:"), newer), disk), nil
}

func (s *Service) names(ctx context.Context, query string, args ...any) (out []counted, err error) {
	rows, err := s.store.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			return nil, err
		}
		out = append(out, counted{core.Plain(name), n})
	}
	return out, rows.Err()
}

// troubles are the warnings of the week, the most frequent first. What concerns the account of one person never was
// among the messages.
func (s *Service) troubles(ctx context.Context, since int64) (out []counted, err error) {
	rows, err := s.store.DB.QueryContext(ctx, `SELECT id, event_enc FROM messages WHERE at >= ? ORDER BY at DESC, id DESC`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	at := map[string]int{}
	for rows.Next() {
		var id, sealed string
		if err := rows.Scan(&id, &sealed); err != nil {
			return nil, err
		}
		e, err := s.open(id, sealed)
		if err != nil || e.Severity == core.SeverityInfo || e.Severity == "" || e.Kind == testKind || e.Kind == core.EventSignIn {
			continue
		}
		key := strings.TrimSpace(e.Title.EN)
		if i, ok := at[key]; ok {
			out[i].n++
			continue
		}
		at[key] = len(out)
		out = append(out, counted{e.Title, 1})
	}
	slices.SortStableFunc(out, func(a, b counted) int { return b.n - a.n })
	return out, rows.Err()
}
