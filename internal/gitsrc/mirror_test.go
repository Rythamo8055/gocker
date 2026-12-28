package gitsrc

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMirrorKeepsWhatIsDeletedElsewhere(t *testing.T) {
	g, addr, root, commits, run := gitServer(t)
	ctx, work, bare := context.Background(), filepath.Join(root, "work"), filepath.Join(root, "acme", "blog.git")
	dir, at := filepath.Join(t.TempDir(), "acme", "blog.git"), time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	room := func() error { return nil }
	mirror := func() Mirror {
		t.Helper()
		at = at.Add(time.Hour)
		m, err := g.mirror(ctx, addr, dir, room, at)
		if err != nil {
			t.Fatal(err)
		}
		run("-C", dir, "fsck", "--full", "--strict")
		return m
	}
	push := func(args ...string) { run(append([]string{"-C", work, "push", "-q", bare}, args...)...) }
	commit := func(text string) string {
		if err := os.WriteFile(filepath.Join(work, "file.txt"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		run("-C", work, "commit", "-qam", text)
		return run("-C", work, "rev-parse", "HEAD")
	}

	run("-C", work, "tag", "-a", "v1", "-m", "first", commits[0])
	run("-C", work, "branch", "merged", commits[1])
	run("-C", work, "checkout", "-q", "-b", "idea")
	idea := commit("an idea")
	run("-C", work, "checkout", "-q", "main")
	push("v1", "merged", "idea")
	if m := mirror(); m.Branches != 3 || m.Tags != 1 || m.Kept != 0 || m.Size == 0 {
		t.Fatalf("first copy: %+v", m)
	}
	if head := run("-C", dir, "rev-parse", "HEAD"); head != commits[2] {
		t.Errorf("HEAD %s", head)
	}
	if m := mirror(); m.Kept != 0 {
		t.Errorf("nothing changed: %+v", m)
	}

	// Somebody rewrites the main branch, moves the tag, and deletes two branches, one of which is in the main branch.
	first := run("-C", work, "rev-parse", "v1")
	run("-C", work, "reset", "-q", "--hard", commits[1])
	other := commit("another way")
	run("-C", work, "tag", "-f", "-a", "v1", "-m", "again", other)
	push("--force", "main", "v1")
	push("--delete", "idea", "merged")
	if m := mirror(); m.Branches != 1 || m.Tags != 1 || m.Kept != 3 {
		t.Errorf("after the damage: %+v", m)
	}
	refs := run("-C", dir, "for-each-ref", "--format=%(refname) %(objectname)")
	for _, want := range []string{"refs/heads/main " + other, "refs/kept/2026-12-28-130000/heads/main " + commits[2], "refs/kept/2026-12-28-130000/heads/idea " + idea, "refs/kept/2026-12-28-130000/tags/v1 " + first} {
		if !strings.Contains(refs, want) {
			t.Errorf("%q is missing in\n%s", want, refs)
		}
	}
	if m := mirror(); m.Kept != 3 {
		t.Errorf("kept twice: %+v", m)
	}

	// A branch where a folder of branches was before does not stop it.
	run("-C", work, "branch", "a/b")
	push("a/b")
	mirror()
	push("--delete", "a/b")
	run("-C", work, "branch", "-D", "a/b")
	run("-C", work, "branch", "a")
	push("a")
	if m := mirror(); m.Branches != 2 {
		t.Errorf("a in place of a/b: %+v", m)
	}

	// The one file brings back everything, also what was deleted.
	file, began := filepath.Join(t.TempDir(), "blog.bundle"), false
	var out bytes.Buffer
	if err := (&Service{git: g}).Bundle(ctx, dir, func() { began = out.Len() == 0 }, &out); err != nil || !began {
		t.Fatal(err, began)
	}
	if err := os.WriteFile(file, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	back := filepath.Join(t.TempDir(), "back")
	run("clone", "-q", "--mirror", file, back)
	if got := run("-C", back, "log", "-1", "--format=%s", "refs/kept/2026-12-28-130000/heads/idea"); got != "an idea" {
		t.Errorf("came back: %q", got)
	}
	plain := filepath.Join(t.TempDir(), "plain")
	run("clone", "-q", dir, plain)
	if got, _ := os.ReadFile(filepath.Join(plain, "file.txt")); string(got) != "another way" {
		t.Errorf("a clone of the copy has %q", got)
	}
}

func TestMirrorAfterItWasCutShort(t *testing.T) {
	g, addr, root, commits, run := gitServer(t)
	ctx, work, bare := context.Background(), filepath.Join(root, "work"), filepath.Join(root, "acme", "blog.git")
	dir, now := filepath.Join(t.TempDir(), "blog.git"), time.Now()
	room := func() error { return nil }
	if _, err := g.mirror(ctx, addr, dir, room, now); err != nil {
		t.Fatal(err)
	}
	// The branches have moved already, but Gocker ended before it noted what was lost.
	if err := writePlaces(filepath.Join(dir, mirrorNotes), []place{{"refs/heads/main", commits[2]}}); err != nil {
		t.Fatal(err)
	}
	run("-C", work, "push", "-q", "--force", bare, commits[0]+":main")
	run("-C", dir, "update-ref", "refs/heads/main", commits[0])
	locks := []string{"HEAD.lock", "packed-refs.lock", "refs/heads/main.lock", "objects/pack/tmp_pack_x"}
	if _, err := os.Stat(filepath.Join(dir, "reftable")); err == nil {
		locks = []string{"HEAD.lock", "reftable/tables.list.lock", "objects/pack/tmp_pack_x"}
	}
	for _, name := range locks {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m, err := g.mirror(ctx, addr, dir, room, now.Add(time.Hour))
	if err != nil || m.Kept != 1 {
		t.Fatalf("%+v, %v", m, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "objects", "pack", "tmp_pack_x")); !os.IsNotExist(err) {
		t.Error("half a download is still there")
	}
	if got := run("-C", dir, "for-each-ref", "--format=%(objectname)", "refs/kept"); got != commits[2] {
		t.Errorf("kept %q", got)
	}

	full := errors.New("no room")
	if _, err := g.mirror(ctx, addr, dir, func() error { return full }, now); !errors.Is(err, full) {
		t.Errorf("without room: %v", err)
	}
	if _, err := g.mirror(ctx, strings.Replace(addr, "blog", "gone", 1), dir, room, now); err == nil {
		t.Error("a repository that is gone")
	}
	if run("-C", dir, "rev-parse", "HEAD") != commits[0] {
		t.Error("a failure changed the copy")
	}
}

func TestMirrorPutsItsFilesTogether(t *testing.T) {
	g, addr, root, _, run := gitServer(t)
	work, dir := filepath.Join(root, "work"), filepath.Join(t.TempDir(), "blog.git")
	for range manyPacks + 2 {
		run("-C", work, "commit", "-q", "--allow-empty", "-m", "more")
		run("-C", work, "push", "-q", filepath.Join(root, "acme", "blog.git"), "main")
		if _, err := g.mirror(context.Background(), addr, dir, func() error { return nil }, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if packs, _ := filepath.Glob(filepath.Join(dir, "objects", "pack", "*.pack")); len(packs) > 3 {
		t.Errorf("%d files", len(packs))
	}
	run("-C", dir, "fsck", "--full")
}

func TestMirrorOfAPrivateRepository(t *testing.T) {
	key, asked := "", 0
	g, addr, _, commits, run := gitServerBehind(t, func(w http.ResponseWriter, r *http.Request) bool {
		user, pass, _ := r.BasicAuth()
		if asked++; user == "x-access-token" && pass == key {
			return false
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(http.StatusUnauthorized)
		return true
	})
	b := newBench(t)
	b.s.git = g
	id := b.connect()
	b.exec(`UPDATE repos SET clone_url=? WHERE id=?`, addr, id)
	dir, room := filepath.Join(t.TempDir(), "blog.git"), func() error { return nil }
	if _, err := b.s.Mirror(context.Background(), id, dir, room); code(err) != "git_token_rejected" || asked == 0 {
		t.Errorf("wrong key: %v", err)
	}
	key = testToken
	if m, err := b.s.Mirror(context.Background(), id, dir, room); err != nil || m.Branches != 1 {
		t.Fatalf("%+v, %v", m, err)
	}
	if run("-C", dir, "rev-parse", "HEAD") != commits[2] {
		t.Error("another commit")
	}
	// The key lies nowhere in the copy, also not in the form in which it is sent.
	sent := access{user: "x-access-token", secret: testToken}.header()[len("Basic "):]
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if text, _ := os.ReadFile(path); bytes.Contains(text, []byte(testToken)) || bytes.Contains(text, []byte(sent)) {
			t.Errorf("the key is in %s", path)
		}
		return nil
	})
}

// On a Mac and on Windows a file “fix” and a file “Fix” are the same one, and Git keeps every branch in a file.
func TestMirrorOfNamesThatDifferInTheirCase(t *testing.T) {
	g, addr, root, commits, run := gitServer(t)
	bare, dir := filepath.Join(root, "acme", "blog.git"), filepath.Join(t.TempDir(), "blog.git")
	probe := filepath.Join(t.TempDir(), "new")
	if v := run("version"); !gitAtLeast(v, 2, 45) {
		t.Skip(v)
	}
	run("init", "-q", "--bare", "-b", "main", "--ref-format=reftable", probe)
	run("-C", probe, "fetch", "-q", bare, "main:refs/heads/main")
	for name, sha := range map[string]string{"Fix": commits[0], "fix": commits[1], "Team/a": commits[0], "team/b": commits[1]} {
		run("-C", probe, "update-ref", "refs/heads/"+name, sha)
	}
	if err := errors.Join(os.RemoveAll(bare), os.Rename(probe, bare)); err != nil {
		t.Fatal(err)
	}
	want := run("-C", bare, "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads")
	for range 2 {
		if m, err := g.mirror(context.Background(), addr, dir, func() error { return nil }, time.Now()); err != nil || m.Branches != 5 || m.Kept != 0 {
			t.Errorf("%+v, %v", m, err)
		}
		if got := run("-C", dir, "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads"); got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	}
}

func TestClash(t *testing.T) {
	here := []place{{"refs/heads/main", shaA}, {"refs/heads/Fix", shaA}, {"refs/heads/Team/a", shaA}, {"refs/heads/Team/b", shaA}}
	for name, want := range map[string]bool{"main": false, "Fix": false, "fix": true, "team/b": true, "new": false} {
		if got := clash(map[string]string{name: shaA}, here); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
