package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

// ring calls a deploy address like a pipeline does.
func ring(s *Service, method, target string) (status int, code string, version int) {
	w := httptest.NewRecorder()
	s.HookHandler().ServeHTTP(w, httptest.NewRequest(method, target, strings.NewReader("what registries send")))
	var out struct {
		Version int
		Error   struct{ Code string }
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out.Error.Code, out.Version
}

func (b *bench) hook(appID string) string {
	b.t.Helper()
	secret := core.NewSecret(32)
	b.must(b.st.SetHook(context.Background(), appID, hookHash(secret), "user_1"))
	return HookPath + secret
}

func TestDeployAddress(t *testing.T) {
	w := newWeb(t)
	app, other := w.addGitApp("a"), w.addGitApp("b")
	path := "/apps/" + app.ID + "/hook"
	if v := w.ok("owner", "GET", path, ""); item(v, "item", "on") != false || item(v, "item", "problem") != nil {
		t.Fatalf("%v", v)
	}
	for _, who := range []string{"dev", "viewer"} { // publishing is allowed for one of them, giving that right away is not
		for _, m := range []string{"GET", "POST", "DELETE"} {
			if status, _, _ := w.call(who, m, path, ""); status != 403 {
				t.Errorf("%s as %s: %d", m, who, status)
			}
		}
	}
	made := w.ok("owner", "POST", path, "")
	first := made["path"].(string)
	if made["url"] != "" || item(made, "item", "public") != false || item(made, "item", "on") != true {
		t.Errorf("a panel nobody reaches from outside: %v", made)
	}
	w.o.HookBase = func() string { return "https://panel.example.com/" }
	made = w.ok("owner", "POST", path, "")
	second := made["path"].(string)
	if made["url"] != "https://panel.example.com"+second || first == second {
		t.Errorf("%v", made)
	}
	secret := strings.TrimPrefix(second, HookPath)
	if raw, _ := json.Marshal(w.ok("owner", "GET", path, "")); strings.Contains(string(raw), secret) {
		t.Error("the address is shown a second time")
	}

	// Strangers learn nothing, and only a POST starts something.
	for _, c := range [][2]string{{"POST", first}, {"GET", second}, {"HEAD", second}, {"POST", HookPath}, {"POST", HookPath + "x"}, {"POST", second + "/"}, {"POST", HookPath + strings.Repeat("a", 5000)}} {
		if status, _, _ := ring(w.Service, c[0], c[1]); status != 404 {
			t.Errorf("%s %.40s: %d", c[0], c[1], status)
		}
	}
	if all, err := w.st.Deployments(context.Background(), app.ID, 10); err != nil || len(all) != 0 {
		t.Fatalf("%d versions, %v", len(all), err)
	}

	sha := strings.Repeat("ab", 20)
	status, _, version := ring(w.Service, "POST", second+"?commit="+strings.ToUpper(sha))
	if status != 202 || version != 1 {
		t.Fatalf("%d, version %d", status, version)
	}
	d, err := w.latest(context.Background(), app.ID)
	w.must(err)
	if got := w.wait(d.ID); got.Status != core.DeployLive || got.Trigger != core.TriggerHook || got.CommitSHA != sha || got.CreatedBy != "" {
		t.Errorf("%+v", got)
	}
	if v := w.ok("owner", "GET", path, ""); item(v, "item", "usedAt").(float64) == 0 {
		t.Error("nobody sees that it was used")
	}
	if status, code, _ := ring(w.Service, "POST", second+"?commit=abc1234"); status != 400 || code != "bad_commit" {
		t.Errorf("half a commit: %d %s", status, code)
	}
	if d, _ := w.latest(context.Background(), other.ID); d != nil {
		t.Error("another app got a version")
	}

	w.must(w.Stop(context.Background(), app.ID))
	if status, code, _ := ring(w.Service, "POST", second); status != 409 || code != "app_stopped" {
		t.Errorf("a stopped app: %d %s", status, code)
	}
	w.ok("owner", "DELETE", path, "")
	w.ok("owner", "DELETE", path, "")
	if status, _, _ := ring(w.Service, "POST", second); status != 404 {
		t.Errorf("after it was taken away: %d", status)
	}
}

func TestDeployAddressIsNotForEveryApp(t *testing.T) {
	w := newWeb(t)
	sent := w.addApp(func(a *core.App) { a.Source, a.Image = core.SourceUpload, "" }, nil, nil)
	pinned := w.addApp(func(a *core.App) { a.Image = "nginx@sha256:" + strings.Repeat("a", 64) }, nil, nil)
	database := w.addApp(func(a *core.App) { a.Image = "postgres:latest" }, nil, nil)
	for want, app := range map[string]core.App{"hook_not_possible": sent, "pinned_image": pinned, "no_main_version": database} {
		if _, code, _ := w.call("owner", "POST", "/apps/"+app.ID+"/hook", ""); code != want {
			t.Errorf("%s: %q", want, code)
		}
		if v := w.ok("owner", "GET", "/apps/"+app.ID+"/hook", ""); item(v, "item", "problem") == nil {
			t.Errorf("%s: the page does not say why", want)
		}
		if _, code, _ := ring(w.Service, "POST", w.hook(app.ID)); code != want { // it had an address before that changed
			t.Errorf("%s when it is called: %q", want, code)
		}
	}
	image := w.addApp(nil, nil, nil)
	if status, code, _ := ring(w.Service, "POST", w.hook(image.ID)+"?commit="+strings.Repeat("a", 40)); status != 409 || code != "no_commits" {
		t.Errorf("a commit of an image: %d %s", status, code)
	}
}

func TestDeployAddressCannotKeepTheMachineBusy(t *testing.T) {
	var c calls
	now := time.Now()
	for i := range hookCalls {
		if !c.allow("a", now.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("call %d", i)
		}
	}
	if c.allow("a", now.Add(time.Minute)) || !c.allow("b", now) {
		t.Error("the limit is for each app")
	}
	if !c.allow("a", now.Add(hookSpan)) {
		t.Error("it never ends")
	}
}

func TestDeployAddressOfAnImage(t *testing.T) {
	f := newShelf(t)
	app := f.addApp(nil, nil, []core.Volume{{Name: "data", Path: "/data"}})
	live := f.live(app.ID)
	path := f.hook(app.ID)
	call := func() core.Deployment {
		t.Helper()
		if status, code, _ := ring(f.Service, "POST", path); status != 202 {
			t.Fatalf("%d %s", status, code)
		}
		return f.wait(f.newest(app).ID)
	}
	if d := call(); d.Status != core.DeploySkipped || f.app(app).CurrentID != live.ID || len(f.saved) != 0 {
		t.Fatalf("the same content: %s, saved %v", d.Status, f.saved)
	}
	f.away = errors.New("no answer")
	if d := call(); d.Status != core.DeployFailed || d.Error.EN != errRegistrySilent.Message.EN || f.app(app).CurrentID != live.ID {
		t.Fatalf("a silent registry: %s %v", d.Status, d.Error)
	}
	f.away = nil
	f.push("second")
	if d := call(); d.Status != core.DeployLive || !slices.Equal(f.saved, []string{app.ID}) {
		t.Fatalf("something newer: %s %v, saved %v", d.Status, d.Error, f.saved)
	}
	f.until("the note to go", func() bool { n, err := f.renewal(context.Background(), app.ID); return n == nil && err == nil })
}

func TestDeployAddressTakesABadImageBack(t *testing.T) {
	r := newRenewer(t)
	before := r.app(r.a).CurrentID
	path := r.hook(r.a.ID)
	r.push("second")
	r.drv.with(func() { r.drv.behave = func(core.InstanceSpec, *core.Instance) error { return errDown } })
	if status, _, _ := ring(r.Service, "POST", path); status != 202 {
		t.Fatal(status)
	}
	d := r.wait(r.newest(r.a).ID)
	r.until("the data to come back", func() bool { return r.told() == 1 })
	if d.Status != core.DeployFailed || r.app(r.a).CurrentID != before || !slices.Equal(r.restored, []string{"bak_" + r.a.ID + " "}) {
		t.Errorf("%s, put back %q", d.Status, r.restored)
	}
}

// It must be no way around the people who have to agree.
func TestDeployAddressWaitsForApproval(t *testing.T) {
	f := newShelf(t)
	app := f.addApp(nil, nil, nil)
	live := f.live(app.ID)
	f.must(f.st.SetRelease(context.Background(), app.ID, core.Release{Approval: core.ApproveOne}))
	f.push("second")
	if status, _, _ := ring(f.Service, http.MethodPost, f.hook(app.ID)); status != 202 {
		t.Fatal(status)
	}
	f.until("the version to wait", func() bool { return f.newest(app).Status == core.DeployWaiting })
	if f.app(app).CurrentID != live.ID {
		t.Error("it went live by itself")
	}
}

// A registry of the Distribution project tells about everything that happens in it.
func TestEventsOfARegistry(t *testing.T) {
	event := func(action, repo, tag string) string {
		return `{"id":"x","action":"` + action + `","target":{"mediaType":"application/vnd.oci.image.index.v1+json","repository":"` + repo + `","tag":"` + tag + `"}}`
	}
	image := core.App{Source: core.SourceImage, Image: "registry.example.com:5000/team/shop"}
	tagged, code := image, core.App{Source: core.SourceGit}
	tagged.Image += ":v2"
	for _, c := range []struct {
		app    core.App
		events string
		want   bool
	}{
		{image, event("push", "team/shop", "latest"), true},
		{image, event("push", "team/shop", ""), false}, // a layer, or one half of an image
		{image, event("pull", "team/shop", "latest"), false},
		{image, event("push", "team/workshop", "latest"), false},
		{image, event("push", "shop", "latest"), true}, // a registry that has the first part of the path from a proxy
		{image, event("push", "team/shop", "v2"), false},
		{tagged, event("push", "team/shop", "v2"), true},
		{tagged, event("push", "team/shop", "latest"), false},
		{image, event("pull", "team/shop", "latest") + "," + event("push", "team/shop", "latest"), true},
		{code, event("push", "team/base", "v1"), true},
		{code, event("pull", "team/base", "v1"), false},
		{image, "", false},
	} {
		if got := newInside(strings.NewReader(`{"events":[`+c.events+`]}`), c.app); got != c.want {
			t.Errorf("%s %s: %v", c.app.Image, c.events, got)
		}
	}
	if newInside(strings.NewReader("no list"), image) {
		t.Error("something that cannot be read starts a version")
	}

	w := newWeb(t)
	app := w.addApp(func(a *core.App) { a.Image = image.Image }, nil, nil)
	path, before := w.hook(app.ID), hookCalls+5
	for range before { // they do not count as calls either
		r := httptest.NewRequest("POST", path, strings.NewReader(`{"events":[`+event("pull", "team/shop", "latest")+`]}`))
		r.Header.Set("Content-Type", "application/vnd.docker.distribution.events.v2+json")
		rec := httptest.NewRecorder()
		w.HookHandler().ServeHTTP(rec, r)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	if all, err := w.st.Deployments(context.Background(), app.ID, 10); err != nil || len(all) != 0 {
		t.Fatalf("%d versions, %v", len(all), err)
	}
}
