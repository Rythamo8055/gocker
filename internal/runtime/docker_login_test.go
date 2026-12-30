package runtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

func TestRegistryOf(t *testing.T) {
	for name, want := range map[string]string{
		"nginx": "docker.io", "me/app": "docker.io", "docker.io/me/app": "docker.io", "index.docker.io/me/app": "docker.io",
		"GHCR.io/me/app": "ghcr.io", "localhost/app": "localhost", "10.0.0.5:5000/app": "10.0.0.5:5000", "registry.example.com/a/b": "registry.example.com",
		"Registry-1.Docker.io/me/app": "docker.io", "docker.io:5000/me/app": "docker.io:5000",
		"example-docker.io/me/app": "example-docker.io", "REGISTRY/me/app": "registry",
	} {
		if got := registryOf(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

func TestSignInsGoOnlyWhereTheyBelong(t *testing.T) {
	f := newFakeEngine(t)
	d := f.driver("")
	d.opts.Logins = func(context.Context) []Login {
		return []Login{{Host: "docker.io", Username: "hubber", Password: "hubpass"}, {Host: "ghcr.io", Username: "me", Password: "ghpass"}, {Host: "private-docker.io", Username: "me", Password: "privatepass"}}
	}
	f.pullStream = `{"status":"Pull complete"}`
	for name, want := range map[string]string{
		"ghcr.io/me/app:1": "ghpass", "me/app:1": "hubpass", "quay.io/me/app:1": "",
		"index.docker.io/me/app:1": "hubpass", "registry-1.docker.io/me/app:1": "hubpass",
		"example-docker.io/me/app:1": "", "private-docker.io/me/app:1": "privatepass", "REGISTRY/me/app:1": "",
	} {
		if _, err := d.Pull(bg, name, io.Discard); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		header := f.headers["POST /images/create"].Get("X-Registry-Auth")
		if want == "" {
			if header != "" {
				t.Errorf("%s: sent registry authentication for an unsaved registry", name)
			}
			continue
		}
		raw, _ := base64.URLEncoding.DecodeString(header)
		var got map[string]string
		_ = json.Unmarshal(raw, &got)
		if got["password"] != want {
			t.Errorf("%s: sent %q", name, raw)
		}
	}
	f.images[appImage] = ownImage(sharedPanel, "app_1")
	f.buildReply = `{"stream":"ok\n"}`
	if _, err := d.Build(bg, buildRequest(t), io.Discard); err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.URLEncoding.DecodeString(f.headers["POST /build"].Get("X-Registry-Config"))
	var all map[string]map[string]string
	if err := json.Unmarshal(raw, &all); err != nil || all[hubServer]["password"] != "hubpass" || all["ghcr.io"]["username"] != "me" {
		t.Errorf("%s %v", raw, err)
	}
}

func TestTryLogin(t *testing.T) {
	d := newFakeEngine(t).driver("")
	if err := d.TryLogin(bg, Login{Host: "ghcr.io", Username: "me", Password: "right"}); err != nil {
		t.Error(err)
	}
	var e *core.Error
	if err := d.TryLogin(bg, Login{Host: "ghcr.io", Username: "me", Password: "wrong"}); !errors.As(err, &e) || e.Code != "login_refused" {
		t.Error(err)
	}
}

func TestTheDockerCommandGetsItsOwnSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DOCKER_CONFIG", home)
	dir, remove, err := cliConfig([]Login{{Host: "ghcr.io", Username: "me", Password: "pass"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Auths map[string]struct{ Auth string }
		Dirs  []string `json:"cliPluginsExtraDirs"`
	}
	if err := json.Unmarshal(raw, &c); err != nil || c.Auths["ghcr.io"].Auth != base64.StdEncoding.EncodeToString([]byte("me:pass")) || len(c.Dirs) != 1 || !strings.HasPrefix(c.Dirs[0], home) {
		t.Errorf("%s %v", raw, err)
	}
	remove()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Error("the password stays on the disk")
	}
	if dir, _, err := cliConfig(nil); dir != "" || err != nil {
		t.Error("without a sign-in the usual settings are right")
	}
}

func TestTheMostExactSignInCounts(t *testing.T) {
	all := []Login{{Host: "ghcr.io", Username: "all"}, {Host: "ghcr.io", Path: "one", Username: "one"}, {Host: "ghcr.io", Path: "one/shop", Username: "shop"},
		{Host: "docker.io", Path: "team", Username: "team"}, {Host: "docker.io", Path: "library", Username: "library"}, {Host: "quay.io", Path: "a", Username: "a"}}
	for image, want := range map[string]string{
		"ghcr.io/one/app:1": "one", "GHCR.io/one/app": "one", "ghcr.io/one/shop": "shop", "ghcr.io/one/shop:2": "shop", "ghcr.io/one/shop/web@sha256:abc": "shop",
		"ghcr.io/one/shopping": "one", "ghcr.io/onemore/app": "all", "ghcr.io/two/app": "all", "team/app:1": "team", "docker.io/team/app": "team",
		"index.docker.io/team/app": "team", "teams/app": "", "nginx": "library", "nginx:1.29": "library", "docker.io/library/nginx": "library",
		"quay.io/a/b": "a", "quay.io/b/a": "", "other.io/one/app": "",
	} {
		got := ""
		if l := loginFor(all, image); l != nil {
			got = l.Username
		}
		if got != want {
			t.Errorf("%s: %q, want %q", image, got, want)
		}
	}
}

func TestABuildCarriesOneSignInForEachRegistry(t *testing.T) {
	one, two, rest := Login{Host: "ghcr.io", Path: "one", Username: "one"}, Login{Host: "ghcr.io", Path: "two", Username: "two"}, Login{Host: "ghcr.io", Username: "all"}
	hub := Login{Host: "docker.io", Username: "hub"}
	for _, c := range []struct {
		all    []Login
		images []string
		want   string
	}{
		{[]Login{hub, rest, one, two}, []string{"", "nginx", "ghcr.io/two/base:1", "ghcr.io/one/base:1"}, "hub two"},
		{[]Login{hub, one, rest, two}, nil, "hub all"},
		{[]Login{one, two}, []string{"ghcr.io/three/base"}, "one"}, // better than none: a COPY may need it
		{nil, []string{"nginx"}, ""},
	} {
		var got []string
		for _, l := range oneEach(c.all, c.images) {
			got = append(got, l.Username)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%v: %v, want %s", c.images, got, c.want)
		}
	}
	if crowded([]Login{hub, one}) || !crowded([]Login{hub, one, two}) {
		t.Error("crowded")
	}
}

func TestImagesOfTwoOrganizations(t *testing.T) {
	f := newFakeEngine(t)
	d := f.driver("")
	d.opts.Logins = func(context.Context) []Login {
		return []Login{{Host: "ghcr.io", Path: "one", Username: "me", Password: "first"}, {Host: "ghcr.io", Path: "two", Username: "me", Password: "second"}}
	}
	f.pullStream = `{"status":"Pull complete"}`
	for name, want := range map[string]string{"ghcr.io/one/app:1": "first", "ghcr.io/two/app:1": "second"} {
		if _, err := d.Pull(bg, name, io.Discard); err != nil {
			t.Fatal(err)
		}
		raw, _ := base64.URLEncoding.DecodeString(f.headers["POST /images/create"].Get("X-Registry-Auth"))
		if !strings.Contains(string(raw), want) {
			t.Errorf("%s: sent %s", name, raw)
		}
	}
}

func TestStagesInAnArchive(t *testing.T) {
	dir, file := t.TempDir(), filepath.Join(t.TempDir(), "x.tar.gz")
	for name, text := range map[string]string{"web/Dockerfile": "FROM ghcr.io/one/base:1\n", "api/prod.Dockerfile": "FROM ghcr.io/two/base AS b\nFROM b\n", "README.md": "FROM nowhere/at-all\n"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := pack(bg, dir, file, io.Discard); err != nil {
		t.Fatal(err)
	}
	stages, err := stagesIn(file)
	if got := strings.Join(strings.Fields(strings.Join(bases(stages), " ")), " "); err != nil || got != "ghcr.io/two/base ghcr.io/one/base:1" {
		t.Errorf("%q %v", got, err)
	}
}
