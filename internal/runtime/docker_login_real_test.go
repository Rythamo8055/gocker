package runtime

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

// TestRealSignIns builds an app on private images of two organizations at one registry. Each lets only its own user in,
// and a build can carry one sign-in for a registry, so the other image has to be here before.
func TestRealSignIns(t *testing.T) {
	if os.Getenv("GOCKER_DOCKER_TEST") != "1" {
		t.Skip("set GOCKER_DOCKER_TEST=1 to use the real engine of this machine")
	}
	docker := dockerCommand(t)
	name := "gocker-test-registry-" + strings.ToLower(core.NewSecret(6))
	docker("run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::5000", "registry:2")
	t.Cleanup(func() { docker("rm", "-f", name) })
	port := docker("port", name, "5000/tcp")
	behind, err := url.Parse("http://" + port)
	if err != nil {
		t.Fatal(err)
	}
	pass := httputil.NewSingleHostReverseProxy(behind)
	director := pass.Director
	pass.Director = func(r *http.Request) { host := r.Host; director(r); r.Host = host } // it names itself in its answers
	pass.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusBadGateway) }
	guard := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, word, ok := r.BasicAuth()
		org, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v2/"), "/")
		if !ok || word != "word of "+user || org != "" && org != user {
			w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		pass.ServeHTTP(w, r)
	}))
	t.Cleanup(guard.Close)
	host := strings.TrimPrefix(guard.URL, "http://")

	// Straight into the registry, past the guard.
	eventually(t, "the registry answers", func() bool {
		res, err := (&http.Client{Timeout: time.Second}).Get("http://" + port + "/v2/")
		if err != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == 200
	})
	docker("pull", "-q", "nginx:1.29-alpine")
	for _, org := range []string{"one", "two"} {
		docker("tag", "nginx:1.29-alpine", port+"/"+org+"/base:1")
		docker("push", "-q", port+"/"+org+"/base:1")
		docker("rmi", port+"/"+org+"/base:1")
	}

	d := NewDocker(DockerOptions{Dir: t.TempDir(), Logins: func(context.Context) []Login {
		return []Login{{Host: host, Path: "one", Username: "one", Password: "word of one"}, {Host: host, Path: "two", Username: "two", Password: "word of two"}}
	}})
	e, panel, err := d.connect(bg)
	if err != nil {
		t.Fatal(err)
	}
	var made []string
	c := NewCompose(ComposeOptions{Docker: d, Dir: t.TempDir(), Store: &oneApp{apps: map[string]core.App{}}})
	t.Cleanup(func() {
		for _, a := range made {
			if strings.HasPrefix(a, "compose/") {
				_ = c.RemoveArtifact(bg, a)
			} else {
				_ = d.RemoveArtifact(bg, a)
			}
		}
		for _, org := range []string{"one", "two"} {
			_ = e.call(bg, "DELETE", "/images/"+host+"/"+org+"/base:1", nil, nil, nil)
		}
		_ = e.call(bg, "DELETE", "/networks/"+networkFor(panel), nil, nil, nil)
	})
	for image, want := range map[string]bool{host + "/one/base:1": true, host + "/two/base:1": true, host + "/three/base:1": false} {
		if _, err := d.Newest(bg, image); (err == nil) != want {
			t.Errorf("%s: %v", image, err)
		}
	}
	two := "FROM " + host + "/one/base:1 AS first\nRUN echo a > /made\nFROM " + host + "/two/base:1\nCOPY --from=first /made /usr/share/nginx/html/made\n"
	id := core.NewID("app")
	app := core.App{ID: id, Slug: "gocker-test-" + strings.ToLower(id[4:12]), Port: 80}
	var log bytes.Buffer
	a, err := d.Build(bg, core.BuildRequest{App: app, DeploymentID: "dep_1", Number: 1, Dir: writeFiles(t, t.TempDir(), map[string]string{"Dockerfile": two})}, &log)
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	made = append(made, a)

	app.Driver, app.Web, app.Compose = core.DriverCompose, true, core.Compose{Service: "web"}
	log.Reset()
	a, err = c.Build(bg, core.BuildRequest{App: app, DeploymentID: "dep_2", Number: 2, Dir: writeFiles(t, t.TempDir(), map[string]string{
		"compose.yaml": "services:\n  web:\n    build: ./web\n  side:\n    image: " + host + "/two/base:1\n", "web/Dockerfile": two,
	})}, &log)
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	made = append(made, a)
}
