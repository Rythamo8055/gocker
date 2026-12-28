package recent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/proxy"
	"github.com/boracomet/gocker/internal/secret"
	"github.com/boracomet/gocker/internal/store"
	"github.com/boracomet/gocker/internal/store/storetest"
)

type who struct{ caps []core.Cap }

func (w *who) Authenticate(*http.Request, string) (*core.Principal, error) {
	return &core.Principal{UserID: "u", Caps: w.caps}, nil
}

func setup(t *testing.T) (*Service, *who, func(method, path, body string) (int, map[string]any)) {
	dir := t.TempDir()
	box, err := secret.Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(storetest.Source(t, filepath.Join(dir, "g.db")), box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s, err := New(st, st)
	if err != nil {
		t.Fatal(err)
	}
	w := &who{caps: []core.Cap{core.CapAll}}
	h := httpx.New(httpx.Options{Auth: w, Modules: []httpx.Module{s}})
	return s, w, func(method, path, body string) (int, map[string]any) {
		r := httptest.NewRequest(method, "/api/v1/logs"+path, strings.NewReader(body))
		r.Header.Set("X-Gocker", "1")
		a := httptest.NewRecorder()
		h.ServeHTTP(a, r)
		var out map[string]any
		_ = json.Unmarshal(a.Body.Bytes(), &out)
		return a.Code, out
	}
}

func entry(path string, stopped proxy.Stop) proxy.Entry {
	return proxy.Entry{Addr: netip.MustParseAddr("203.0.113.7"), AppID: "app_1", Method: "GET", Host: "shop.example.com", Path: path, Status: 200, Took: 12 * time.Millisecond, Stopped: stopped}
}

func TestRing(t *testing.T) {
	r := ring[int]{max: 3}
	if list, n := r.after(0); len(list) != 0 || n != 0 {
		t.Error(list, n)
	}
	for i := 1; i <= 5; i++ {
		r.add(i)
	}
	for after, want := range map[int64]string{0: "[3 4 5]", 1: "[3 4 5]", 3: "[4 5]", 5: "[]", 9: "[3 4 5]", -1: "[3 4 5]"} {
		if list, n := r.after(after); fmt.Sprint(list) != want || n != 5 {
			t.Errorf("after %d: %v %d", after, list, n)
		}
	}
	r.clear()
	r.add(6)
	if list, n := r.after(5); fmt.Sprint(list) != "[6]" || n != 6 {
		t.Error(list, n)
	}
}

func TestRequests(t *testing.T) {
	s, w, call := setup(t)
	if s.Wants(false) || !s.Wants(true) {
		t.Error("requests are kept before anybody asked for it")
	}
	s.Note(entry("/bad", proxy.Banned))
	_, stopped := call("GET", "/stopped", "")
	if list := stopped["items"].([]any); len(list) != 1 || list[0].(map[string]any)["stopped"] != "banned" {
		t.Errorf("%v", stopped)
	}
	if _, out := call("GET", "/requests", ""); out["on"] != false || len(out["items"].([]any)) != 0 {
		t.Errorf("%v", out)
	}
	if code, _ := call("PUT", "/requests", `{}`); code != 400 {
		t.Error(code)
	}
	if code, out := call("PUT", "/requests", `{"on":true}`); code != 200 || out["on"] != true || !s.Wants(false) {
		t.Errorf("%d %v", code, out)
	}
	s.Note(entry("/a\nb/"+strings.Repeat("x", 5000), proxy.Pass))
	s.Note(entry("/slow", proxy.TooFast))
	_, out := call("GET", "/requests", "")
	list := out["items"].([]any)
	if len(list) != 2 {
		t.Fatalf("%v", out)
	}
	first := list[0].(map[string]any)
	if p := first["path"].(string); strings.Contains(p, "\n") || len(p) > 320 || first["address"] != "203.0.113.7" || first["ms"] != 12.0 {
		t.Errorf("%v", first)
	}
	since := int64(out["since"].(float64))
	if _, out := call("GET", fmt.Sprintf("/requests?after=1&since=%d", since), ""); len(out["items"].([]any)) != 1 {
		t.Errorf("only what is new: %v", out)
	}
	if _, out := call("GET", "/requests?after=1&since=5", ""); len(out["items"].([]any)) != 2 {
		t.Errorf("numbers from before a restart: %v", out)
	}
	if again, err := New(s.st, s.st); err != nil || !again.Wants(false) {
		t.Error("the choice did not stay", err)
	}
	if _, _ = call("PUT", "/requests", `{"on":false}`); s.Wants(false) {
		t.Error("still on")
	}
	if _, out := call("GET", "/requests", ""); len(out["items"].([]any)) != 0 {
		t.Errorf("the list stayed: %v", out)
	}
	w.caps = []core.Cap{core.CapNetwork}
	for _, path := range []string{"/requests", "/stopped", "/panel"} {
		if code, _ := call("GET", path, ""); code != 403 {
			t.Errorf("%s for somebody who may not do everything: %d", path, code)
		}
	}
}

func TestKeep(t *testing.T) {
	var b bytes.Buffer
	l := slog.New(Keep(slog.NewTextHandler(&b, nil)))
	l.Debug("not wanted")
	l.With("app", "blog").WithGroup("disk").Warn("almost full", "free", 5, slog.Group("of", "all", "10 GB"), "err", errors.New("a\nb"))
	_, _, call := setup(t)
	_, out := call("GET", "/panel", "")
	list := out["items"].([]any)
	last := list[len(list)-1].(map[string]any)
	if want := `almost full app=blog disk.free=5 disk.of.all="10 GB" disk.err="a\nb"`; last["text"] != want || last["level"] != "warn" {
		t.Errorf("%v", last)
	}
	if strings.Contains(fmt.Sprint(list), "not wanted") || !strings.Contains(b.String(), "disk.free=5") {
		t.Errorf("%s", b.String())
	}
}
