package uptime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
)

type madeSign struct {
	Item signView
	Path string
	URL  string
}

func (w *world) call(method, path string) int {
	rec := httptest.NewRecorder()
	w.s.SignHandler().ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec.Code
}

func (w *world) sign(id string) sign {
	w.t.Helper()
	x, err := w.s.oneSign(w.t.Context(), id)
	if err != nil {
		w.t.Fatal(err)
	}
	return x
}

func (w *world) wait(from time.Time) time.Duration {
	w.t.Helper()
	all, err := w.s.signs(w.t.Context())
	if err != nil {
		w.t.Fatal(err)
	}
	return w.s.overdue(w.t.Context(), all, &from)
}

func signWorld(t *testing.T) (w *world, move func(time.Duration), made madeSign) {
	w = setup(t)
	now := time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	w.s.now = func() time.Time { return now }
	if code := w.do("POST", "/signs", gin.H{"name": "Night backup", "every": 86400, "grace": 3600}, &made); code != 200 || made.URL != "" || !strings.HasPrefix(made.Path, SignPath) {
		t.Fatalf("%d %+v", code, made)
	}
	return w, func(d time.Duration) { now = now.Add(d) }, made
}

func TestSignStaysAway(t *testing.T) {
	w, move, made := signWorld(t)
	start, id := w.s.now(), made.Item.ID
	move(90 * 24 * time.Hour)
	if d := w.wait(start); d != 0 || w.notes.kinds() != "" {
		t.Fatalf("before the first call nothing is expected: %s %q", d, w.notes.kinds())
	}
	if code := w.call("GET", made.Path); code != 200 || w.sign(id).Status != statusUp {
		t.Fatal(code, w.sign(id))
	}
	move(24*time.Hour + 59*time.Minute)
	if d := w.wait(start); d != time.Minute || w.notes.kinds() != "" {
		t.Fatalf("it may be an hour late: %s %q", d, w.notes.kinds())
	}
	move(time.Minute)
	for range 2 {
		w.wait(start)
	}
	if x := w.sign(id); x.Status != statusDown || w.notes.kinds() != core.EventSiteDown || strings.Contains(x.Error.EN, "panel") {
		t.Fatalf("%+v %q", x, w.notes.kinds())
	}
	move(time.Hour)
	w.call("POST", made.Path)
	if x := w.sign(id); x.Status != statusUp || !x.Error.IsZero() || w.notes.kinds() != core.EventSiteDown+" "+core.EventSiteUp {
		t.Fatalf("%+v %q", x, w.notes.kinds())
	}
}

// While the panel was off nobody could call it, so a call gets its hour after the start, and people hear of the doubt.
func TestSignWhilePanelWasOff(t *testing.T) {
	w, move, made := signWorld(t)
	w.call("GET", made.Path)
	move(48 * time.Hour)
	start := w.s.now()
	if d := w.wait(start); d != time.Hour || w.notes.kinds() != "" {
		t.Fatalf("%s %q", d, w.notes.kinds())
	}
	move(time.Hour)
	w.wait(start)
	if x := w.sign(made.Item.ID); x.Status != statusDown || !strings.Contains(x.Error.EN, "panel itself") {
		t.Fatalf("%+v", x)
	}
}

func TestSignOffline(t *testing.T) {
	w, move, made := signWorld(t)
	start := w.s.now()
	w.call("GET", made.Path)
	w.s.proved = true
	w.s.knock = func(context.Context) bool { return false }
	move(26 * time.Hour)
	if d := w.wait(start); d != time.Minute || w.notes.kinds() != "" {
		t.Errorf("without a line nobody can call: %s %q", d, w.notes.kinds())
	}
}

func TestSignSaysItFailed(t *testing.T) {
	w, _, made := signWorld(t)
	for range 2 {
		if code := w.call("POST", made.Path+"/fail"); code != 200 {
			t.Fatal(code)
		}
	}
	if w.sign(made.Item.ID).Status != statusDown || w.notes.kinds() != core.EventSiteDown {
		t.Errorf("%q", w.notes.kinds())
	}
}

func TestSignAddress(t *testing.T) {
	w, move, made := signWorld(t)
	w.s.o.HookBase = func() string { return "https://panel.example.com/" }
	for _, c := range [][2]string{{"GET", SignPath}, {"GET", SignPath + "x"}, {"GET", SignPath + "/fail"}, {"DELETE", made.Path}} {
		if code := w.call(c[0], c[1]); code != 404 {
			t.Errorf("%v: %d", c, code)
		}
	}
	var next madeSign
	if w.do("POST", "/signs/"+made.Item.ID+"/address", nil, &next); next.URL != "https://panel.example.com"+next.Path || next.Path == made.Path {
		t.Fatalf("%+v", next)
	}
	if w.call("GET", made.Path) != 404 || w.call("GET", next.Path) != 200 {
		t.Error("only the new address counts")
	}
	// A pause is no alarm, neither while it lasts nor right after it.
	rule := gin.H{"name": "Night backup", "every": 86400, "grace": 3600, "enabled": false}
	start := w.s.now()
	w.do("PUT", "/signs/"+made.Item.ID, rule, nil)
	move(72 * time.Hour)
	w.wait(start)
	rule["enabled"] = true
	w.do("PUT", "/signs/"+made.Item.ID, rule, nil)
	if d := w.wait(start); d != time.Hour || w.notes.kinds() != "" {
		t.Errorf("%s %q", d, w.notes.kinds())
	}
	move(25 * time.Hour)
	if w.wait(start); w.notes.kinds() != core.EventSiteDown {
		t.Errorf("after the pause it is expected again: %q", w.notes.kinds())
	}
	if code := w.do("DELETE", "/signs/"+made.Item.ID, nil, nil); code != 200 || w.call("GET", next.Path) != 404 {
		t.Error(code)
	}
}

func TestSignRules(t *testing.T) {
	w := setup(t)
	for _, in := range []gin.H{{}, {"name": strings.Repeat("x", 81)}, {"name": "x", "every": 59}, {"name": "x", "every": 32 * 86400}, {"name": "x", "grace": 0}} {
		if code := w.do("POST", "/signs", in, nil); code != http.StatusBadRequest {
			t.Errorf("%v: %d", in, code)
		}
	}
	w.who.Caps = []core.Cap{core.CapMonitoring}
	if code := w.do("GET", "/signs", nil, nil); code != 403 {
		t.Error(code)
	}
}

// The loop sleeps until something is expected, and a call wakes it.
func TestRunSigns(t *testing.T) {
	w := setup(t)
	var made madeSign
	w.do("POST", "/signs", gin.H{"name": "Quick"}, &made)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.s.runSigns(ctx) }()
	defer func() { stop(); <-done }()
	time.Sleep(50 * time.Millisecond)
	if _, err := w.s.st.DB.Exec(`UPDATE signs SET every=0, grace=1`); err != nil {
		t.Fatal(err)
	}
	w.call("GET", made.Path)
	for end := time.Now().Add(10 * time.Second); w.notes.kinds() == "" && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
	}
	if w.notes.kinds() != core.EventSiteDown {
		t.Errorf("%q", w.notes.kinds())
	}
}
