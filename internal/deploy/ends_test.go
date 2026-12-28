package deploy

import (
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

func (b *bench) ended() {
	b.t.Helper()
	b.reconcile(bg)
	b.until("the end of the apps", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return !b.ending })
}

func TestAppWithAnEnd(t *testing.T) {
	b := newBench(t)
	pass := b.passes()
	a, kept := b.addApp(nil, nil, nil), b.addApp(nil, nil, nil)
	other := b.addApp(nil, nil, nil)
	for _, x := range []core.App{a, kept, other} {
		b.live(x.ID)
	}
	end := b.now().Add(time.Hour).UnixMilli()
	b.must(b.st.SetEnd(bg, a.ID, end, 0))
	b.must(b.st.SetEnd(bg, kept.ID, end, 0))
	b.ended()
	if b.app(a.ID).Desired != core.StateRunning {
		t.Fatal("stopped before its time")
	}
	pass(61 * time.Minute)
	b.ended()
	if x := b.app(a.ID); x.Desired != core.StateStopped || x.EndsTold == 0 || !slices.Contains(b.notes.kinds(), core.EventAppEnds) {
		t.Fatalf("%+v %v", x, b.notes.kinds())
	}
	b.must(b.Start(bg, kept.ID)) // somebody wants to keep this one
	pass(23 * time.Hour)
	b.ended()
	if b.app(a.ID).ID == "" || b.app(kept.ID).EndsAt != 0 {
		t.Error("deleted too early, or an app that was started again still ends")
	}
	pass(2 * time.Hour)
	b.ended()
	if _, err := b.st.App(bg, a.ID); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("it is still there: %v", err)
	}
	if b.app(kept.ID).Desired != core.StateRunning || b.app(other.ID).Desired != core.StateRunning {
		t.Error("another app ended too")
	}
}

func TestEndIsChosenByPeople(t *testing.T) {
	w := newWeb(t)
	a := w.addApp(nil, nil, nil)
	path, in := "/apps/"+a.ID, func(d time.Duration) string {
		return `{"at":` + strconv.FormatInt(time.Now().Add(d).UnixMilli(), 10) + `}`
	}
	if got := item(w.ok("owner", "PUT", path+"/end", in(48*time.Hour)), "item", "endsAt"); got.(float64) == 0 {
		t.Error(got)
	}
	for _, d := range []time.Duration{-time.Hour, 400 * 24 * time.Hour} {
		w.refuse("owner", "PUT", path+"/end", in(d), "bad_value")
	}
	w.ok("owner", "PUT", path+"/end", `{"at":0}`)
	if w.app(a.ID).EndsAt != 0 {
		t.Error("the end is still there")
	}
	id := item(w.ok("owner", "POST", path+"/copy", `{"name":"For a week","days":7}`), "item", "id").(string)
	if left := time.Until(time.UnixMilli(w.app(id).EndsAt)); left < 6*24*time.Hour || left > 8*24*time.Hour {
		t.Errorf("%s", left)
	}
}
