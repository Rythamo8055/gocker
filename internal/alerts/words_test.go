package alerts

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

// hear checks for total while the app writes lines in front of each check.
func (w *world) hear(t *testing.T, total time.Duration, lines ...string) {
	t.Helper()
	for range int(total / checkEvery) {
		w.now = w.now.Add(checkEvery)
		rules, err := w.s.rules(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		w.s.ears.arrange(rules, w.now)
		for _, l := range lines {
			w.s.ears.hear("a", l, w.now)
			w.s.ears.hear("b", "PANIC elsewhere", w.now)
		}
		if err := w.s.check(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

func wordsWorld(t *testing.T) *world {
	t.Helper()
	w := setup(t)
	if err := w.s.st.CreateApp(context.Background(), core.App{ID: "a", Slug: "a", Name: "Blog", Source: "image", Driver: "docker", Desired: core.StateRunning, CreatedBy: "x"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.st.DB.Exec(`INSERT INTO alert_rules (id, metric, threshold, for_seconds, app_id, enabled, word, created_at) VALUES ('r','words',3,300,'a',1,'Panic:',1)`); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestWordsInTheOutput(t *testing.T) {
	w := wordsWorld(t)
	w.hear(t, time.Minute, "all is well")
	w.hear(t, 20*time.Second, "PANIC: nil map")
	w.hear(t, 5*time.Minute, "all is well")
	w.hear(t, 20*time.Second, "panic: again") // the first two are too old to count
	if len(*w.sent) != 0 {
		t.Fatalf("too early: %+v", *w.sent)
	}
	w.hear(t, time.Minute, "panic: again")
	if kinds(*w.sent) != "alert.firing" || !strings.Contains((*w.sent)[0].Title.EN, "Panic:") {
		t.Fatalf("%+v", *w.sent)
	}
	w.hear(t, 4*time.Minute, "fine")
	w.hear(t, 10*time.Second, "panic: once more")
	w.hear(t, 4*time.Minute, "fine")

	// Gocker starts again: it does not know yet whether the text stays away.
	again := New(Options{Store: w.s.st, Notify: w.sent, Audit: w.s.st})
	again.usage, again.now = w.u, w.s.now
	w.s = again
	w.hear(t, 4*time.Minute, "fine")
	if len(*w.sent) != 1 {
		t.Fatalf("told again or closed too early: %+v", (*w.sent)[1:])
	}
	w.hear(t, 2*time.Minute, "fine")
	if len(*w.sent) != 2 || (*w.sent)[1].Kind != core.EventAlertResolved {
		t.Fatalf("%+v", *w.sent)
	}
}

func TestOnlyAppsWithSuchARuleAreFollowed(t *testing.T) {
	w := wordsWorld(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var got []string
		w.s.follow = func(ctx context.Context, id string, emit func(service, line string)) {
			got = append(got, id)
			emit("", "panic: here")
			<-ctx.Done()
			got = append(got, id+" left")
		}
		done := make(chan struct{})
		go func() { defer close(done); w.s.listen(ctx) }()
		time.Sleep(checkEvery + time.Second)
		synctest.Wait()
		if n, _, _ := w.s.ears.count("r", w.s.now()); n != 1 || len(got) != 1 {
			t.Errorf("%v lines, followed %v", n, got)
		}
		if _, err := w.s.st.DB.Exec(`UPDATE alert_rules SET enabled=0`); err != nil {
			t.Fatal(err)
		}
		time.Sleep(checkEvery + time.Second)
		synctest.Wait()
		if len(got) != 2 || got[1] != "a left" {
			t.Errorf("still followed: %v", got)
		}
		cancel()
		<-done
	})
}

func TestWordsAreChecked(t *testing.T) {
	w := wordsWorld(t)
	p := &core.Principal{UserID: "o", Caps: []core.Cap{core.CapAll}}
	good := rule{Metric: metricWords, Threshold: 1, ForSeconds: 300, AppID: "a", Word: "error"}
	if err := w.s.validate(context.Background(), p, good); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*rule){
		"no app":        func(r *rule) { r.AppID = "" },
		"short":         func(r *rule) { r.Word = "x" },
		"two lines":     func(r *rule) { r.Word = "a\nb" },
		"half a line":   func(r *rule) { r.Threshold = 1.5 },
		"none at all":   func(r *rule) { r.Threshold = 0 },
		"very seldom":   func(r *rule) { r.ForSeconds = 100000 },
		"another one's": func(r *rule) { r.AppID = "unknown" },
	} {
		r := good
		change(&r)
		if w.s.validate(context.Background(), p, r) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
