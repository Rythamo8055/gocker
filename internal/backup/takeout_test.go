package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/runtime"
)

func (d *fakeDriver) Shape(context.Context, string, []core.Volume) (runtime.Shape, error) {
	return runtime.Shape{Home: "/srv", Platform: "linux/arm64"}, nil
}

func (d *fakeDriver) SaveImage(_ context.Context, artifact string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("image " + artifact)), nil
}

// specs answers like the module deploy.
func (w *world) specs(env map[string][]core.EnvVar) {
	w.s.o.Spec = func(ctx context.Context, id string) (core.InstanceSpec, error) {
		app, err := w.st.App(ctx, id)
		if err != nil {
			return core.InstanceSpec{}, err
		}
		vols, err := w.st.Volumes(ctx, id)
		if id == "app_a" {
			app.Source, app.Port, app.Web, app.MemoryMB, app.RunCmd = core.SourceGit, 3000, true, 256, "exec serve $PORT"
		}
		return core.InstanceSpec{App: app, Artifact: "gocker/" + app.Slug + ":1", Env: env[id], Volumes: vols,
			Files: map[string][]core.ConfigFile{"app_a": {{Path: "conf/app.ini", Content: "x=1"}}}[id]}, err
	}
}

func (w *world) pack(who, app string) map[string]string {
	w.t.Helper()
	code, _, raw, _ := w.call(who, "POST", "/backups/package", `{"appId":"`+app+`"}`, true)
	if code != 200 {
		w.t.Fatalf("%d %s", code, raw)
	}
	id := strings.Split(string(raw), `"`)[3]
	for i := 0; ; i++ {
		_, _, raw, _ := w.call(who, "GET", "/backups/package/"+id, "", false)
		if strings.Contains(string(raw), "true") {
			break
		}
		if i > 500 || strings.Contains(string(raw), "error") {
			w.t.Fatalf("not ready: %s", raw)
		}
		time.Sleep(10 * time.Millisecond)
	}
	code, _, raw, _ = w.call(who, "GET", "/backups/package/"+id+"/file", "", true)
	if code != 200 {
		w.t.Fatalf("%d %s", code, raw)
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	must(w.t, err)
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		must(w.t, err)
		b, err := io.ReadAll(r)
		must(w.t, err)
		out[f.Name] = string(b)
	}
	return out
}

func TestPackage(t *testing.T) {
	w := newWorld(t)
	w.app("app_a", core.StateRunning, nil)
	w.app("app_db", core.StateRunning, map[string]map[string]string{"data": {"table": "rows"}, "empty": nil})
	delete(w.drv.vols, "app_db/empty")
	w.app("app_other", core.StateRunning, map[string]map[string]string{"data": {"x": "y"}})
	w.specs(map[string][]core.EnvVar{
		"app_a":  {{Key: "DATABASE_URL", Value: "postgres://u:p$1@app-db:5432/x"}, {Key: "NOTE", Value: "a \"b\"\n\\c"}, {Key: "PORT", Value: "1"}},
		"app_db": {{Key: "PASSWORD", Value: "secret", Secret: true}},
	})

	_, _, raw, _ := w.call("owner", "GET", "/backups/package?app=app_a", "", false)
	if got := string(raw); !strings.Contains(got, `"id":"app_db"`) || strings.Contains(got, "app_other") || strings.Contains(got, "secret") {
		t.Errorf("plan: %s", got)
	}

	got := w.pack("owner", "app_a")
	top := "app-a/"
	if got[top+"app-a.env"] != "DATABASE_URL=\"postgres://u:p\\$1@app-db:5432/x\"\nNOTE=\"a \\\"b\\\"\\n\\\\c\"\nPORT=\"3000\"\n" {
		t.Errorf("env: %s", got[top+"app-a.env"])
	}
	if got[top+"app-db.env"] != "PASSWORD=\"secret\"\n" || got[top+"images/app-a.tar"] != "image gocker/app-a:1" || got[top+"files/app-a/1-app.ini"] != "x=1" {
		t.Errorf("%q", slices.Sorted(maps.Keys(got)))
	}
	if _, there := got[top+"images/app-db.tar"]; there {
		t.Error("an image that can be downloaded was packed too")
	}
	if got[top+"data/app-db-data.tar"] != string(tarOf(map[string]string{"table": "rows"})) {
		t.Error("the data is not as it was")
	}
	var sheet struct {
		Services map[string]struct {
			Image   string
			Command []string
			Ports   []string
			Memory  string `yaml:"mem_limit"`
			Volumes []any
		}
		Volumes map[string]any
	}
	must(t, yaml.Unmarshal([]byte(got[top+"compose.yaml"]), &sheet))
	a := sheet.Services["app-a"]
	if a.Command[0] != "exec serve $$PORT" || a.Ports[0] != "127.0.0.1:8080:3000" || a.Memory != "256m" || len(sheet.Services["app-db"].Ports) != 0 || len(sheet.Volumes) != 2 {
		t.Errorf("%+v", sheet)
	}
	if !strings.Contains(got[top+"compose.yaml"], `"/srv/conf/app.ini"`) {
		t.Error("a file beside the code has to go into the folder the image runs in")
	}
	if fill := sheet.Services["gocker-fill"].Command[0]; !strings.Contains(fill, "app-db-data.tar") || strings.Contains(fill, "empty") {
		t.Errorf("fill: %s", fill)
	}
	if text := got[top+"README.md"]; !strings.Contains(text, "docker load -i images/app-a.tar\ndocker compose run --rm gocker-fill\ndocker compose up -d") || !strings.Contains(text, "linux/arm64") {
		t.Errorf("readme: %s", text)
	}
	if did := w.dep.did(); !strings.Contains(did, "stop") || strings.Contains(did, "app_a") {
		t.Errorf("only apps with data have to stop: %s", did)
	}
	if w.desired("app_db") != core.StateRunning {
		t.Error("the database did not start again")
	}
	if files := w.files(); slices.ContainsFunc(files, func(n string) bool { return strings.Contains(n, "secret") }) {
		t.Errorf("%v", files)
	}
}

func TestPackageIsNotForEverybody(t *testing.T) {
	w := newWorld(t)
	w.app("app_a", core.StateRunning, nil)
	w.app("app_db", core.StateRunning, map[string]map[string]string{"data": {"table": "rows"}})
	w.specs(map[string][]core.EnvVar{"app_a": {{Key: "DB", Value: "app-db"}}})
	if code, _, _, _ := w.call("owner", "POST", "/backups/package", `{"appId":"app_a"}`, false); code != 403 {
		t.Errorf("without the password: %d", code)
	}
	if code, _, _, _ := w.call("keeper", "POST", "/backups/package", `{"appId":"app_db"}`, true); code != 404 {
		t.Errorf("an app of others: %d", code)
	}
	for name := range w.pack("keeper", "app_a") { // keeper has no rights on the database
		if strings.Contains(name, "app-db") {
			t.Errorf("%s was handed out", name)
		}
	}
	id := w.s.packing.id
	if code, _, _, _ := w.call("owner", "GET", "/backups/package/"+id+"/file", "", true); code != 404 {
		t.Errorf("the package of somebody else: %d", code)
	}
	w.s.dropParcel(w.s.packing)
	if code, what, _, _ := w.call("keeper", "GET", "/backups/package/"+id+"/file", "", true); code != 404 || what != "package_gone" {
		t.Errorf("after its time: %d %s", code, what)
	}
}

func TestFailedPackageLeavesNothing(t *testing.T) {
	w := newWorld(t)
	w.app("app_a", core.StateRunning, map[string]map[string]string{"data": {"table": "rows"}})
	w.specs(nil)
	w.drv.onRead = func(context.Context, string) (io.ReadCloser, error) { return nil, io.ErrUnexpectedEOF }
	_, _, raw, _ := w.call("owner", "POST", "/backups/package", `{"appId":"app_a"}`, true)
	id := strings.Split(string(raw), `"`)[3]
	code := 200
	for i := 0; i < 500 && code == 200; i++ {
		time.Sleep(10 * time.Millisecond)
		code, _, raw, _ = w.call("owner", "GET", "/backups/package/"+id, "", false)
	}
	if code != 500 {
		t.Errorf("%d %s", code, raw)
	}
	if w.desired("app_a") != core.StateRunning || len(w.files()) != 0 {
		t.Errorf("%s, left: %v", w.desired("app_a"), w.files())
	}
}
