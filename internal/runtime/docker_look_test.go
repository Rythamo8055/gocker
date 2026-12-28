package runtime

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

// The images of a version can be read before it runs. Nothing is started and nothing stays.
func TestLookBeforeStart(t *testing.T) {
	f := newFakeEngine(t)
	d := f.driver("")
	f.pullStream, f.digestName = `{"status":"Pull complete"}`, "nginx"
	ref, err := d.Pull(bg, "nginx:1.27", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	f.forget()
	list, done, err := d.Look(bg, core.InstanceSpec{App: core.App{ID: "app_1", Slug: "one"}, Artifact: ref})
	if err != nil || len(list) != 1 || list[0].Container == "" {
		t.Fatalf("%+v %v", list, err)
	}
	if _, err := d.Images(bg, list[0].Container); err != nil {
		t.Error("it is gone already:", err)
	}
	if all, err := d.List(bg); err != nil || len(all) != 0 {
		t.Errorf("it counts as an app: %+v %v", all, err)
	}
	done()
	done()
	if _, err := d.Images(bg, list[0].Container); err == nil || f.did("POST /containers/"+list[0].Container+"/start") {
		t.Error("it stayed or was started")
	}
	f.pullStream = "no such image"
	if _, _, err := d.Look(bg, core.InstanceSpec{Artifact: "nope:1"}); err == nil {
		t.Error("an image that is not there was opened")
	}

	dir := t.TempDir()
	c := NewCompose(ComposeOptions{Docker: d, Dir: dir})
	base := filepath.Join(dir, "app_1")
	_ = os.MkdirAll(base, 0o700)
	_ = os.WriteFile(filepath.Join(base, "dep_1.json"), []byte(`{"file":"compose.yaml","images":{"web":"`+ref+`","worker":"`+ref+`"}}`), 0o600)
	_ = os.WriteFile(filepath.Join(base, "dep_1.tar.gz"), nil, 0o600)
	list, done, err = c.Look(bg, core.InstanceSpec{App: core.App{ID: "app_1", Slug: "one"}, Artifact: "compose/app_1/dep_1"})
	if err != nil || len(list) != 1 || list[0].Service != "web" || list[0].Name != "nginx" {
		t.Fatalf("%+v %v", list, err)
	}
	done()
}
