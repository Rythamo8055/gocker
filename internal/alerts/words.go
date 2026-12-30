package alerts

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/boracomet/gocker/internal/calm"
)

// A rule about words counts the lines of an app that contain them. The lines themselves are not kept.

const slots = 60 // the time a rule looks back over is counted in so many parts

// ear counts for one rule.
type ear struct {
	rule  rule
	word  string // in small letters
	since time.Time
	parts []part // the oldest first
}

type part struct {
	at time.Time
	n  int
}

type ears struct {
	mu  sync.Mutex // never held together with a query: apps may write a lot
	all map[string]*ear
}

func (e *ear) window() time.Duration { return time.Duration(e.rule.ForSeconds) * time.Second }

// arrange keeps an ear for every rule about words that is on and returns the apps to listen to.
func (e *ears) arrange(rules []rule, now time.Time) (apps []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	next := map[string]*ear{}
	for _, r := range rules {
		if r.Metric != metricWords || !r.Enabled {
			continue
		}
		one := e.all[r.ID]
		if one == nil || one.rule.Word != r.Word || one.rule.AppID != r.AppID || one.rule.ForSeconds != r.ForSeconds {
			one = &ear{word: strings.ToLower(r.Word), since: now}
		}
		one.rule = r
		next[r.ID] = one
		if !slices.Contains(apps, r.AppID) {
			apps = append(apps, r.AppID)
		}
	}
	e.all = next
	return apps
}

func (e *ears) hear(appID, line string, now time.Time) {
	line = strings.ToLower(line)
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, one := range e.all {
		if one.rule.AppID != appID || !strings.Contains(line, one.word) {
			continue
		}
		if n := len(one.parts); n > 0 && now.Sub(one.parts[n-1].at) < one.window()/slots {
			one.parts[n-1].n++
		} else {
			one.forget(now)
			one.parts = append(one.parts, part{now, 1})
		}
	}
}

func (e *ear) forget(now time.Time) {
	e.parts = slices.DeleteFunc(e.parts, func(p part) bool { return now.Sub(p.at) > e.window() })
}

// count is how many lines came within the time of a rule. quiet tells that none came for all of that time.
func (e *ears) count(id string, now time.Time) (n float64, quiet, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	one := e.all[id]
	if one == nil {
		return 0, false, false
	}
	one.forget(now)
	for _, p := range one.parts {
		n += float64(p.n)
	}
	return n, n == 0 && now.Sub(one.since) >= one.window(), true
}

// listen follows the output of the apps that rules about words name, until ctx ends.
func (s *Service) listen(ctx context.Context) {
	var all sync.WaitGroup
	defer all.Wait()
	running := map[string]context.CancelFunc{}
	look := time.NewTicker(checkEvery)
	defer look.Stop()
	for {
		if rules, err := s.rules(ctx); err == nil {
			want := s.ears.arrange(rules, s.now())
			for id, stop := range running {
				if !slices.Contains(want, id) {
					stop()
					delete(running, id)
				}
			}
			for _, id := range want {
				if running[id] != nil {
					continue
				}
				fctx, stop := context.WithCancel(ctx)
				running[id] = stop
				all.Go(func() {
					calm.Keep(fctx, "warnings about words", func(ctx context.Context) {
						s.follow(ctx, id, func(_, line string) { s.ears.hear(id, line, s.now()) })
					})
				})
			}
		}
		select {
		case <-ctx.Done():
			for _, stop := range running {
				stop()
			}
			return
		case <-look.C:
		}
	}
}
