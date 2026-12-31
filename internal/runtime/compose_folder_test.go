package runtime

import (
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
)

// yard is a folder of a project on this machine, with the scripts of the workshop running in the shell of this machine.
type yard struct {
	t         *testing.T
	top, work string
}

func newYard(t *testing.T, files map[string]string) *yard {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("the workshop is a Linux container")
	}
	for _, tool := range []string{"sh", "tar", "sort", "xargs", "sha256sum", "awk"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	return &yard{t, writeFiles(t, t.TempDir(), files), t.TempDir()}
}

func (y *yard) sh(script string, args ...string) string {
	y.t.Helper()
	script = strings.ReplaceAll(script, workDir, y.work)
	cmd := exec.Command("sh", append([]string{"-c", script, "sh"}, args...)...)
	var said strings.Builder
	cmd.Stderr = &said
	out, err := cmd.Output()
	if err != nil {
		y.t.Fatalf("%v\n%s", err, said.String())
	}
	return string(out)
}

func (y *yard) note(name string, text []byte) {
	y.t.Helper()
	if err := os.WriteFile(filepath.Join(y.work, name), text, 0o600); err != nil {
		y.t.Fatal(err)
	}
}

func (y *yard) look(v version) folder {
	y.t.Helper()
	y.note("dirs", lines(v.dirs))
	y.note("files", lines(v.files))
	f, err := readFolder(y.sh(folderScript, y.top))
	if err != nil {
		y.t.Fatal(err)
	}
	return f
}

func (y *yard) carryOut(tree, deployment, how string, f folder, pl plan) {
	y.t.Helper()
	_ = os.Remove(filepath.Join(y.work, "tree.tar.gz"))
	if tree != "" {
		raw, err := os.ReadFile(tree)
		if err != nil {
			y.t.Fatal(err)
		}
		y.note("tree.tar.gz", raw)
	}
	for _, n := range orders(how, f, pl) {
		y.note(n.name, n.text)
	}
	y.sh(layScript, y.top, "app_1", deployment, how)
}

func (y *yard) version(files map[string]string) (string, version) {
	y.t.Helper()
	tree := filepath.Join(y.t.TempDir(), "tree.tar.gz")
	if err := packFolder(bg, writeFiles(y.t, y.t.TempDir(), files), "", tree, io.Discard); err != nil {
		y.t.Fatal(err)
	}
	return tree, y.in(tree)
}

func (y *yard) in(tree string) version {
	y.t.Helper()
	c, err := look(tree)
	if err != nil {
		y.t.Fatal(err)
	}
	v, err := versionIn(tree, c)
	if err != nil {
		y.t.Fatal(err)
	}
	return v
}

func (y *yard) lay(deployment string, files map[string]string) plan {
	y.t.Helper()
	tree, _ := y.version(files)
	return y.layTree(deployment, tree)
}

func (y *yard) layTree(deployment, tree string) plan {
	y.t.Helper()
	v := y.in(tree)
	f := y.look(v)
	stale := f.stale("app_1", deployment)
	if stale {
		f = f.given()
	}
	pl, err := f.plan(v)
	if err != nil {
		y.t.Fatal(err)
	}
	if stale {
		y.carryOut("", deployment, "own", f, plan{})
	}
	if len(pl.skip) > 0 {
		if tree, err = without(tree, pl.skip); err != nil {
			y.t.Fatal(err)
		}
	}
	y.carryOut(tree, deployment, "lay", f, pl)
	return pl
}

// leave starts a version without code, made when the files of the version over lay there.
func (y *yard) leave(deployment, over string) plan {
	y.t.Helper()
	return y.leaveAs(deployment, over, false)
}

func (y *yard) leaveAs(deployment, over string, unlinked bool) plan {
	y.t.Helper()
	f := y.look(version{})
	if f.app == "" || f.over {
		return plan{}
	}
	how, pl := f.leave(over, unlinked)
	if how == "over" {
		deployment = f.by
	}
	y.carryOut("", deployment, how, f, pl)
	return pl
}

// cut is lay on a machine that goes off right before the given step.
func (y *yard) cut(deployment string, files map[string]string, step string) {
	y.t.Helper()
	tree, v := y.version(files)
	f := y.look(v)
	pl, err := f.plan(v)
	if err != nil {
		y.t.Fatal(err)
	}
	raw, err := os.ReadFile(tree)
	if err != nil {
		y.t.Fatal(err)
	}
	y.note("tree.tar.gz", raw)
	for _, n := range orders("lay", f, pl) {
		y.note(n.name, n.text)
	}
	early, _, ok := strings.Cut(layScript, step)
	if !ok {
		y.t.Fatalf("no step %q", step)
	}
	y.sh(early, y.top, "app_1", deployment, "lay")
}

// has compares everything in the folder but what we keep there for ourselves.
func (y *yard) has(when string, want map[string]string) {
	y.t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(y.top, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(y.top, p)
		if rel == ownDir {
			return filepath.SkipDir
		}
		if d.Type().IsRegular() {
			raw, err := os.ReadFile(p)
			got[filepath.ToSlash(rel)] = string(raw)
			return err
		}
		return nil
	})
	if err != nil {
		y.t.Fatal(err)
	}
	if !maps.Equal(got, want) {
		y.t.Errorf("%s the folder holds\n%v\nwant\n%v", when, got, want)
	}
}

func (y *yard) read(name string) string {
	raw, err := os.ReadFile(filepath.Join(y.top, filepath.FromSlash(name)))
	if err != nil {
		return "-"
	}
	return string(raw)
}

func TestLayIntoFolder(t *testing.T) {
	old := map[string]string{".env": "A=machine", "compose.yaml": "old", "web/a [1].txt": "a", "web/gone.txt": "x", "data/live.db": "live", "conf/app.conf": "by hand"}
	y := newYard(t, old)
	pl := y.lay("dep_1", map[string]string{".env": "A=repo", "compose.yaml": "1", "web/a [1].txt": "a", "web/b.txt": "b", "conf/app.conf": "1", "data/seed.txt": "seed", "-n": "dash"})
	if !slices.Equal(pl.replaced, []string{"compose.yaml", "conf/app.conf"}) || !slices.Equal(pl.left, []string{".env"}) {
		t.Errorf("replaced %q, left %q", pl.replaced, pl.left)
	}
	first := map[string]string{".env": "A=machine", "compose.yaml": "1", "web/a [1].txt": "a", "web/b.txt": "b", "web/gone.txt": "x", "conf/app.conf": "1", "data/live.db": "live", "data/seed.txt": "seed", "-n": "dash"}
	y.has("after the first version", first)
	if y.read(".gocker/before/conf/app.conf") != "by hand" {
		t.Error("what was replaced is not kept")
	}

	// The project writes into one file of the repository and somebody changes another one by hand. The repository changes
	// only the second, gives up a third and stops to follow a fourth, which the project has changed meanwhile.
	writeFiles(t, y.top, map[string]string{"data/seed.txt": "written by the app", "conf/app.conf": "by hand again", "web/b.txt": "changed here"})
	pl = y.lay("dep_2", map[string]string{"compose.yaml": "2", "web/a [1].txt": "a", "conf/app.conf": "2", "data/seed.txt": "seed"})
	if !slices.Equal(pl.replaced, []string{"conf/app.conf"}) || !slices.Equal(pl.left, []string{"data/seed.txt", "web/b.txt"}) {
		t.Errorf("replaced %q, left %q", pl.replaced, pl.left)
	}
	y.has("after the second version", map[string]string{".env": "A=machine", "compose.yaml": "2", "web/a [1].txt": "a", "web/b.txt": "changed here", "web/gone.txt": "x",
		"conf/app.conf": "2", "data/live.db": "live", "data/seed.txt": "written by the app"})
	if y.read(".gocker/before/conf/app.conf") != "by hand" || y.read(".gocker/replaced/dep_2/conf/app.conf") != "by hand again" {
		t.Error("what was changed by hand is not kept")
	}

	// The same once more changes nothing.
	pl = y.lay("dep_2", map[string]string{"compose.yaml": "2", "web/a [1].txt": "a", "conf/app.conf": "2", "data/seed.txt": "seed"})
	if len(pl.first)+len(pl.again)+len(pl.drop)+len(pl.fresh) != 0 {
		t.Errorf("the same version again: %+v", pl)
	}

	// Back to the time before the repository.
	if f := y.look(version{}); f.app != "app_1" || f.by != "dep_2" || f.over {
		t.Errorf("the files belong to %q %q %v", f.app, f.by, f.over)
	}
	y.leave("dep_0", "")
	old["web/b.txt"], old["data/seed.txt"] = "changed here", "written by the app"
	y.has("back again", old)
	if _, err := os.Stat(filepath.Join(y.top, ownDir, "files")); !os.IsNotExist(err) {
		t.Errorf("it still counts as laid: %v", err)
	}
}

func TestLayCutOff(t *testing.T) {
	y := newYard(t, map[string]string{"a": "old"})
	files := map[string]string{"a": "1", "b": "1", ".env": "A=repo"}
	const removing, done = "[ ! -s $W/drop ]", `case "$4" in`
	y.cut("dep_1", files, removing)
	y.has("cut off", map[string]string{"a": "old"})
	y.lay("dep_1", files)
	y.has("at the second try", files)
	y.leave("dep_0", "")
	y.has("back again", map[string]string{"a": "old"})

	// Cut off after the files were laid, but before we know that all of them are.
	y.cut("dep_2", files, done)
	y.has("cut off late", files)
	y.leave("dep_0", "")
	y.has("back from the first one", map[string]string{"a": "old"})
	if y.read(".gocker/replaced/dep_0/b") != "1" {
		t.Error("nobody knows whose file it was, and it is gone")
	}
	y.lay("dep_3", files)
	y.cut("dep_4", map[string]string{"a": "2", "b/c": "2", "d/e": "2"}, done)
	y.has("cut off in the next one", map[string]string{"a": "2", "b/c": "2", "d/e": "2", ".env": "A=repo"})
	y.lay("dep_3", files)
	y.has("back to the one before", files)
	y.leave("dep_0", "")
	y.has("back to the beginning", map[string]string{"a": "old"})
}

// Without the repository a folder belongs to the machine again. Later versions must not take that for our files.
func TestFolderUnlinked(t *testing.T) {
	y := newYard(t, map[string]string{"a": "old", "data": "live"})
	first := map[string]string{"a": "1", "b": "1", "data": "live"}
	y.lay("dep_1", map[string]string{"a": "1", "b": "1"})
	y.leave("dep_2", "dep_1")
	y.has("unlinked", first)

	// That version did not work, and the one from the repository goes on.
	y.lay("dep_1", map[string]string{"a": "1", "b": "1"})
	if f := y.look(version{}); f.over || y.read(".gocker/before/a") != "old" {
		t.Errorf("lost what was there before: %v %q", f.over, y.read(".gocker/before/a"))
	}

	// This one works. Somebody changes a file by hand, and later the app is linked again.
	y.leave("dep_3", "dep_1")
	writeFiles(t, y.top, map[string]string{"b": "by hand"})
	hand := map[string]string{"a": "1", "b": "by hand", "data": "live"}
	pl := y.lay("dep_4", map[string]string{"a": "4", "b": "4", "c": "4"})
	if !slices.Equal(pl.replaced, []string{"a", "b"}) {
		t.Errorf("replaced %q", pl.replaced)
	}
	y.has("linked again", map[string]string{"a": "4", "b": "4", "c": "4", "data": "live"})
	y.leave("dep_3", "dep_1")
	y.has("back to the one without it", hand)
	if y.read(".gocker/replaced/dep_4/a") != "old" {
		t.Error("what the first repository had replaced is gone")
	}

	// Unlinked, the files stay for a version from before the repository too, also when no other one has started since.
	y.lay("dep_4", map[string]string{"a": "4", "b": "4"})
	y.leaveAs("dep_0", "", true)
	y.has("an old version after unlinking", map[string]string{"a": "4", "b": "4", "data": "live"})
	if f := y.look(version{}); !f.over || y.read(".gocker/before/b") != "by hand" {
		t.Errorf("not left to the machine: %v, before %q", f.over, y.read(".gocker/before/b"))
	}

	// The files of another app are not ours either.
	y.lay("dep_5", map[string]string{"a": "5"})
	if f := y.look(version{}); !f.stale("app_2", "dep_5") || f.stale("app_1", "dep_5") || f.stale("app_1", "") {
		t.Errorf("whose are they: %+v", f)
	}
}

func TestFolderInTheWay(t *testing.T) {
	y := newYard(t, map[string]string{"conf": "a file", "page/index.html": "x"})
	refused := func(files map[string]string) {
		t.Helper()
		_, v := y.version(files)
		_, err := y.look(v).plan(v)
		wantCode(t, err, "in_the_way")
	}
	refused(map[string]string{"conf/a": "1"})
	refused(map[string]string{"page": "1"})
	y.has("untouched", map[string]string{"conf": "a file", "page/index.html": "x"})

	// Docker makes an empty folder for a file that is not there yet. And a version may turn its own folder into a file.
	if err := os.Mkdir(filepath.Join(y.top, "app.conf"), 0o755); err != nil {
		t.Fatal(err)
	}
	y.lay("dep_1", map[string]string{"app.conf": "1", "x/y/z": "1", "w": "1"})
	y.lay("dep_2", map[string]string{"app.conf": "1", "x": "2", "w/v": "2"})
	y.has("after both", map[string]string{"conf": "a file", "page/index.html": "x", "app.conf": "1", "x": "2", "w/v": "2"})
}

// What was a file before us and a folder in the last version is a file again.
func TestFolderBecomesFileAgain(t *testing.T) {
	y := newYard(t, map[string]string{"p": "machine", "q/keep": "machine"})
	if err := os.Mkdir(filepath.Join(y.top, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	y.lay("dep_1", map[string]string{"p": "1", "q/r/s": "1", "empty/t": "1"})
	y.lay("dep_2", map[string]string{"p/x/y": "2", "q/r/s": "2"})
	y.leave("dep_0", "")
	y.has("back again", map[string]string{"p": "machine", "q/keep": "machine"})
	for name, there := range map[string]bool{"q/r": false, "empty": true, ownDir: false} {
		if _, err := os.Stat(filepath.Join(y.top, name)); (err == nil) != there {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A link of the repository may become a folder. One of the machine stays.
func TestLinkBecomesFolder(t *testing.T) {
	y := newYard(t, map[string]string{"m": "machine"})
	dir := writeFiles(t, t.TempDir(), map[string]string{"config/a": "1", "config/sub/b": "1"})
	if err := os.Symlink("config", filepath.Join(dir, "conf")); err != nil {
		t.Skip(err)
	}
	tree := filepath.Join(t.TempDir(), "tree.tar.gz")
	if err := packFolder(bg, dir, "", tree, io.Discard); err != nil {
		t.Fatal(err)
	}
	y.layTree("dep_1", tree)
	if y.read("conf/a") != "1" {
		t.Fatal("the link is not there")
	}
	y.lay("dep_2", map[string]string{"config/a": "1", "conf/a": "2", "conf/sub/b": "2"})
	y.has("as a folder", map[string]string{"m": "machine", "config/a": "1", "conf/a": "2", "conf/sub/b": "2"})
	y.layTree("dep_3", tree)
	if to, err := os.Readlink(filepath.Join(y.top, "conf")); err != nil || to != "config" {
		t.Errorf("as a link again: %q %v", to, err)
	}
	y.leave("dep_0", "")
	y.has("back again", map[string]string{"m": "machine"})
}

func TestFolderWithLinks(t *testing.T) {
	y := newYard(t, map[string]string{"compose.yaml": "1"})
	disk := writeFiles(t, t.TempDir(), map[string]string{"photo": "mine", "settings": "mine"})
	for name, to := range map[string]string{"uploads": disk, "settings.json": filepath.Join(disk, "settings")} {
		if err := os.Symlink(to, filepath.Join(y.top, name)); err != nil {
			t.Skip(err)
		}
	}
	pl := y.lay("dep_1", map[string]string{"compose.yaml": "2", "uploads/.keep": "", "uploads/sub/photo": "theirs", "settings.json": "{}"})
	if !slices.Equal(pl.left, []string{"uploads", "settings.json"}) {
		t.Errorf("left %q", pl.left)
	}
	left, err := os.ReadDir(disk)
	if err != nil || len(left) != 2 {
		t.Errorf("something was put on the other disk: %v %v", left, err)
	}
	if to, err := os.Readlink(filepath.Join(y.top, "uploads")); err != nil || to != disk {
		t.Errorf("the link leads to %q now: %v", to, err)
	}
	if y.read("compose.yaml") != "2" || y.read("settings.json") != "mine" {
		t.Errorf("%q %q", y.read("compose.yaml"), y.read("settings.json"))
	}
}

// Somebody moves a folder with our files to another disk and leaves a link in its place. Nothing behind it is touched, and
// neither the next version nor the one from before the repository stumbles over it.
func TestFolderMovedBehindLink(t *testing.T) {
	disk := func(y *yard) string {
		t.Helper()
		to := filepath.Join(t.TempDir(), "conf")
		if err := os.Rename(filepath.Join(y.top, "conf"), to); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, filepath.Join(y.top, "conf")); err != nil {
			t.Skip(err)
		}
		return to
	}
	same := func(when, dir string) {
		t.Helper()
		(&yard{t: t, top: dir}).has(when, map[string]string{"a": "1", "b": "1", "sub/c": "1"})
	}
	files := map[string]string{"compose.yaml": "1", "conf/a": "1", "conf/b": "1", "conf/sub/c": "1"}

	y := newYard(t, map[string]string{"compose.yaml": "old", "conf/a": "old", "conf/sub/c": "old"})
	y.lay("dep_1", files)
	there := disk(y)
	pl := y.leave("dep_0", "")
	if !slices.Equal(pl.left, []string{"conf/a", "conf/sub/c"}) || y.read("compose.yaml") != "old" {
		t.Errorf("left %q, compose.yaml is %q", pl.left, y.read("compose.yaml"))
	}
	same("after going back", there)
	if y.read(".gocker/replaced/dep_0/conf/a") != "old" {
		t.Error("what was kept is gone, although it could not be given back")
	}

	y = newYard(t, map[string]string{"compose.yaml": "old", "conf/a": "old"})
	y.lay("dep_1", files)
	there = disk(y)
	if pl := y.lay("dep_2", map[string]string{"compose.yaml": "2"}); len(pl.drop) != 0 {
		t.Errorf("would remove %q", pl.drop)
	}
	same("after a version without that folder", there)
	y.lay("dep_3", files)
	same("after one with it", there)
	if to, err := os.Readlink(filepath.Join(y.top, "conf")); err != nil || to != there {
		t.Errorf("the link leads to %q now: %v", to, err)
	}
}

// A start that was cut off and begins again must not lose what it had saved.
func TestLeaveCutOff(t *testing.T) {
	y := newYard(t, map[string]string{"a": "old"})
	y.lay("dep_1", map[string]string{"a": "1"})
	writeFiles(t, y.top, map[string]string{"a": "by hand"})
	f := y.look(version{})
	how, pl := f.leave("", false)
	if err := os.Remove(filepath.Join(y.work, "tree.tar.gz")); err != nil {
		t.Fatal(err)
	}
	for _, n := range orders(how, f, pl) {
		y.note(n.name, n.text)
	}
	early, _, ok := strings.Cut(layScript, `case "$4" in`)
	if !ok {
		t.Fatal("the script has no such step any more")
	}
	y.sh(early, y.top, "app_1", "dep_0", how)
	y.has("cut off", map[string]string{"a": "old"})
	y.leave("dep_0", "")
	y.has("at the second try", map[string]string{"a": "old"})
	if got := y.read(".gocker/replaced/dep_0/a"); got != "by hand" {
		t.Errorf("the changed file is lost: %q", got)
	}
}

// What a container writes into our list must not lead us out of the folder.
func TestFolderListFromOthers(t *testing.T) {
	y := newYard(t, map[string]string{"in/compose.yaml": "1", "secret": "x"})
	y.top = filepath.Join(y.top, "in")
	sum := strings.Repeat("a", 64)
	writeFiles(t, y.top, map[string]string{".gocker/app": "app_1\n", ".gocker/files": sum + " ../secret\n" + sum + " /etc/passwd\n" + sum + " fine\n"})
	f := y.look(version{})
	if !maps.Equal(f.was, map[string]string{"fine": sum}) || len(f.is) != 0 {
		t.Errorf("believed %+v", f)
	}
}

func TestViewOfVersion(t *testing.T) {
	y := newYard(t, map[string]string{".env": "A=machine", "app.env": "B=machine", "data/big": "x", "src/token": "t", "keys/a/one": "1", "keys/a/other": "x", "keys/two": "2", "keys/b": "x", "top": "3", ".git/config": "x", ".gocker/files": "", "src/old.go": "package old"})
	tree, v := y.version(map[string]string{"compose.yaml": "1", "src/main.go": "package main", ".env": "A=repo"})
	raw, err := os.ReadFile(tree)
	if err != nil {
		t.Fatal(err)
	}
	y.note("tree.tar.gz", raw)
	y.note("dirs", lines(v.dirs))
	folder := y.top
	y.top = filepath.Join(t.TempDir(), "srv", "shop")
	y.sh(viewScript, y.top, folder)
	if y.read(".env") != "A=machine" || y.read("app.env") != "B=machine" || y.read("src/token") != "t" || y.read("data/big") != "x" || y.read(".git/config") != "-" {
		t.Errorf("compose sees %q %q %q %q %q", y.read(".env"), y.read("app.env"), y.read("src/token"), y.read("data/big"), y.read(".git/config"))
	}
	y.sh(unlinkScript, y.top, "src/token", "keys/a/one", "keys/two", "top")
	for name, want := range map[string]string{"src/token": "t", "keys/a/one": "1", "keys/two": "2", "top": "3"} {
		if y.read(name) != want {
			t.Errorf("the secret %s of the build is gone", name)
		}
		if err := os.Remove(filepath.Join(y.top, filepath.FromSlash(name))); err != nil {
			t.Error(err)
		}
	}
	if left, err := os.ReadDir(filepath.Join(y.top, "keys")); err != nil || len(left) != 1 { // only the folder a
		t.Errorf("the build sees more than its secrets: %v %v", left, err)
	}
	y.has("for the build", map[string]string{"compose.yaml": "1", "src/main.go": "package main", ".env": "A=machine"})
	if raw, _ := os.ReadFile(filepath.Join(folder, "data", "big")); string(raw) != "x" {
		t.Errorf("the folder itself was changed: %q", raw)
	}
}

func TestPackFolder(t *testing.T) {
	dir := writeFiles(t, t.TempDir(), map[string]string{"apps/shop/compose.yaml": "1", "apps/shop/.gocker/files": "x", "README": "x"})
	outside := writeFiles(t, t.TempDir(), map[string]string{"secret": "x"})
	file := filepath.Join(t.TempDir(), "tree.tar.gz")
	if err := packFolder(bg, dir, "apps/shop", file, io.Discard); err != nil {
		t.Fatal(err)
	}
	if c, err := look(file); err != nil || !slices.Equal(c.files, []string{"compose.yaml"}) {
		t.Errorf("packed %q %v", c.files, err)
	}
	wantCode(t, packFolder(bg, dir, "apps/other", file, io.Discard), "no_folder")
	if err := os.Symlink(outside, filepath.Join(dir, "apps", "out")); err != nil {
		t.Skip(err)
	}
	wantCode(t, packFolder(bg, dir, "apps/out", file, io.Discard), "no_folder")
}
