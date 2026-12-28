package extend

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/gitsrc"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/secret"
	"github.com/boracomet/gocker/internal/store"
	"github.com/boracomet/gocker/internal/store/storetest"
)

type told struct {
	mu   sync.Mutex
	list []core.Event
}

func (n *told) Notify(_ context.Context, e core.Event) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.list = append(n.list, e)
}

type bench struct {
	t         *testing.T
	s         *Service
	st        *store.Store
	data      string
	told      *told
	confirmed int
	h         http.Handler
}

func newBench(t *testing.T) *bench {
	data := t.TempDir()
	box, err := secret.Open(data, "test")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(storetest.Source(t, filepath.Join(data, "gocker.db")), box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	b := &bench{t: t, st: st, data: data, told: &told{}}
	b.s = New(Options{Store: st, Audit: st, Notify: b.told, DataDir: data, Git: gitsrc.New(gitsrc.Options{Store: st, Audit: st, DataDir: data}), Confirm: func(*gin.Context) { b.confirmed++ }})
	gin.SetMode(gin.TestMode)
	e := gin.New()
	api := e.Group("", func(c *gin.Context) {
		p := &core.Principal{UserID: "usr_1", Caps: []core.Cap{core.CapAll}}
		if c.GetHeader("Who") == "guest" {
			p.Caps = []core.Cap{core.CapBackups, core.CapReposManage}
		}
		httpx.SetUser(c, p)
	})
	b.s.Routes(api, api)
	b.h = e
	return b
}

func (b *bench) repo(id, name, url string) {
	b.t.Helper()
	if _, err := b.st.DB.Exec(`INSERT INTO repos (id, provider, full_name, clone_url, default_branch, private, created_at) VALUES (?,?,?,?,?,?,?)`, id, "git", name, url, "main", 0, 1); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) call(method, path, body string, out any) (int, string) {
	b.t.Helper()
	r := httptest.NewRequest(method, "/extensions"+path, strings.NewReader(body))
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	if w.Code == 200 && out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			b.t.Fatal(err, w.Body)
		}
	}
	var e struct{ Error struct{ Code string } }
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	return w.Code, e.Error.Code
}

// made puts a real copy in the place of a row, as if it had been fetched.
func (b *bench) made(c repoCopy) {
	b.t.Helper()
	bin, err := exec.LookPath("git")
	if err != nil {
		b.t.Skip("git is not installed")
	}
	work := b.t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main", work}, {"-C", work, "commit", "-q", "--allow-empty", "-m", "one"}, {"clone", "-q", "--mirror", work, c.Place}} {
		cmd := exec.Command(bin, args...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=A", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=A", "GIT_COMMITTER_EMAIL=a@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			b.t.Fatal(err, string(out))
		}
	}
	if _, err := b.st.DB.Exec(`UPDATE repo_copies SET ok_at=1, tried_at=1 WHERE id=?`, c.ID); err != nil {
		b.t.Fatal(err)
	}
}

func TestOffUntilSomebodyTurnsItOn(t *testing.T) {
	b := newBench(t)
	b.repo("r1", "acme/blog", "https://git.example.com/acme/blog.git")
	var list struct {
		Items []struct {
			ID string
			On bool
		}
	}
	if code, _ := b.call("GET", "", "", &list); code != 200 || len(list.Items) != 1 || list.Items[0].On {
		t.Fatalf("%d %+v", code, list)
	}
	if next, on := b.s.round(context.Background()); on || next != 0 {
		t.Errorf("it works while it is off: %v %v", next, on)
	}
	var v repoView
	if b.call("GET", "/repos", "", &v); v.On || v.Hours != 24 || !v.All || len(v.Items) != 0 || len(v.Repos) != 1 {
		t.Errorf("%+v", v)
	}
	if _, err := os.Stat(filepath.Join(b.data, "repositories")); !os.IsNotExist(err) {
		t.Error("a folder was made while it is off")
	}
	if _, code := b.call("POST", "/repos/run", "", nil); code != "extension_off" {
		t.Errorf("run: %s", code)
	}
	r := httptest.NewRequest("GET", "/extensions/repos", nil)
	r.Header.Set("Who", "guest")
	w := httptest.NewRecorder()
	if b.h.ServeHTTP(w, r); w.Code != 403 {
		t.Errorf("a role without all rights: %d", w.Code)
	}
}

func TestChoiceOfRepositories(t *testing.T) {
	b := newBench(t)
	b.repo("r1", "acme/blog", "https://github.com/acme/blog.git")
	b.repo("r2", "Acme/Blog", "git@github.com:Acme/Blog.git")
	b.repo("r3", "../..//etc", "ssh://git@10.0.0.1:2222/x")
	var v repoView
	if code, e := b.call("PUT", "/repos", `{"on":true,"all":false,"hours":24,"folder":"","repoIds":["r1"]}`, &v); code != 200 || len(v.Items) != 1 || v.Items[0].Place != filepath.Join(b.data, "repositories", "github.com", "acme", "blog.git") {
		t.Fatalf("%d %s %+v", code, e, v)
	}
	b.call("PUT", "/repos", `{"on":true,"all":true,"hours":24,"folder":"","repoIds":[]}`, &v)
	seen := map[string]bool{}
	for _, c := range v.Items {
		in, err := filepath.Rel(filepath.Join(b.data, "repositories"), c.Place)
		if err != nil || !filepath.IsLocal(in) || seen[strings.ToLower(in)] {
			t.Errorf("place %s", c.Place)
		}
		seen[strings.ToLower(in)] = true
	}
	if len(v.Items) != 3 {
		t.Fatalf("%+v", v.Items)
	}
	// A repository that is connected later joins by itself; one that is taken out keeps its copy.
	b.repo("r4", "acme/shop", "https://github.com/acme/shop.git")
	set, _ := b.s.repoSettings(context.Background())
	if err := b.s.arrange(context.Background(), set, nil); err != nil {
		t.Fatal(err)
	}
	b.call("PUT", "/repos", `{"on":true,"all":false,"hours":6,"folder":"","repoIds":["r4"]}`, &v)
	active := 0
	for _, c := range v.Items {
		if c.Active {
			active++
		}
	}
	if len(v.Items) != 4 || active != 1 {
		t.Errorf("%d rows, %d active", len(v.Items), active)
	}
	inside, _ := json.Marshal(filepath.Join(b.data, "repositories", "x"))
	for body, want := range map[string]string{
		`{"on":true,"hours":5}`:                                  "hours_invalid",
		`{"on":true,"hours":24,"folder":"relative"}`:             "folder_invalid",
		`{"on":true,"hours":24,"folder":"/not/there"}`:           "folder_invalid",
		`{"on":true,"hours":24,"folder":` + string(inside) + `}`: "folder_invalid",
	} {
		if _, code := b.call("PUT", "/repos", body, nil); code != want {
			t.Errorf("%s: %s", body, code)
		}
	}
}

func TestCopyOutlivesItsRepository(t *testing.T) {
	b := newBench(t)
	b.repo("r1", "acme/blog", "https://git.example.com/acme/blog.git")
	var v repoView
	b.call("PUT", "/repos", `{"on":true,"all":true,"hours":24,"folder":"","repoIds":[]}`, &v)
	c := v.Items[0]
	if _, code := b.call("GET", "/repos/copies/"+c.ID+"/download", "", nil); code != "copy_missing" {
		t.Errorf("download before the first copy: %s", code)
	}
	b.made(c)
	r := httptest.NewRecorder()
	b.h.ServeHTTP(r, httptest.NewRequest("GET", "/extensions/repos/copies/"+c.ID+"/download", nil))
	if r.Code != 200 || !bytes.HasPrefix(r.Body.Bytes(), []byte("# v2 git bundle")) || !strings.Contains(r.Header().Get("Content-Disposition"), `"acme-blog.bundle"`) {
		t.Errorf("download: %d %v", r.Code, r.Header())
	}
	if _, code := b.call("DELETE", "/repos/copies/"+c.ID, "", nil); code != "copy_wanted" {
		t.Errorf("deleting a copy that is wanted: %s", code)
	}
	if _, err := b.st.DB.Exec(`DELETE FROM repos WHERE id='r1'`); err != nil {
		t.Fatal(err)
	}
	if next, on := b.s.round(context.Background()); !on || next <= 0 {
		t.Errorf("round: %v %v", next, on)
	}
	b.call("GET", "/repos", "", &v)
	if len(v.Items) != 1 || v.Items[0].RepoID != "" {
		t.Fatalf("%+v", v.Items)
	}
	if _, err := os.Stat(filepath.Join(c.Place, "HEAD")); err != nil {
		t.Error("the copy is gone")
	}
	// The same repository comes back and finds its copy.
	b.repo("r2", "acme/blog", "https://git.example.com/acme/blog.git")
	b.call("PUT", "/repos", `{"on":true,"all":true,"hours":24,"folder":"","repoIds":[]}`, &v)
	if len(v.Items) != 1 || v.Items[0].ID != c.ID || v.Items[0].RepoID != "r2" {
		t.Fatalf("%+v", v.Items)
	}
	b.call("PUT", "/repos", `{"on":false,"all":false,"hours":24,"folder":"","repoIds":[]}`, &v)
	b.s.hold(c.ID)
	if _, code := b.call("DELETE", "/repos/copies/"+c.ID, "", nil); code != "copy_busy" {
		t.Errorf("deleting a copy in use: %s", code)
	}
	b.s.release(c.ID)
	if code, e := b.call("DELETE", "/repos/copies/"+c.ID, "", &v); code != 200 || len(v.Items) != 0 {
		t.Errorf("%d %s %+v", code, e, v.Items)
	}
	if _, err := os.Stat(filepath.Join(b.data, "repositories", "git.example.com")); !os.IsNotExist(err) {
		t.Error("empty folders are left")
	}
}

func TestFolderOnAnotherDisk(t *testing.T) {
	b := newBench(t)
	b.repo("r1", "acme/blog", "https://git.example.com/acme/blog.git")
	disk := filepath.Join(t.TempDir(), "disk")
	if err := os.Mkdir(disk, 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(folder string) (v repoView) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"on": true, "all": true, "hours": 24, "folder": folder, "repoIds": []string{}})
		if code, e := b.call("PUT", "/repos", string(body), &v); code != 200 {
			t.Fatal(code, e)
		}
		return v
	}
	v := put(disk)
	if b.confirmed != 1 || v.Items[0].Place != filepath.Join(disk, "git.example.com", "acme", "blog.git") {
		t.Fatalf("%d %+v", b.confirmed, v.Items)
	}
	if put(disk); b.confirmed != 1 {
		t.Error("asked for the password again although the folder is the same")
	}
	// Without the disk nothing is written, and nothing is deleted.
	if err := os.Rename(disk, disk+".away"); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	b.s.now = func() time.Time { return at }
	for range tellAfter + 2 {
		b.s.round(context.Background())
		at = at.Add(retry)
	}
	if _, err := os.Stat(disk); !os.IsNotExist(err) {
		t.Error("the folder was made again on the wrong disk")
	}
	if len(b.told.list) != 1 {
		t.Errorf("%d messages", len(b.told.list))
	}
	b.call("GET", "/repos", "", &v)
	if v.Problem.EN == "" || v.Items[0].Error.EN != errFolderGone.Message.EN {
		t.Errorf("%+v", v)
	}
	// Back to the usual folder: a new copy begins there.
	if v = put(""); v.Items[0].TriedAt != 0 || !strings.HasPrefix(v.Items[0].Place, b.data) {
		t.Errorf("%+v", v.Items)
	}
	b.s.free = func(string) (uint64, error) { return leastFree - 1, nil }
	b.s.round(context.Background())
	if b.call("GET", "/repos", "", &v); v.Items[0].Error.EN != errNoRoom.Message.EN {
		t.Errorf("full disk: %+v", v.Items[0].Error)
	}
}

func TestDeletesOnlyCopies(t *testing.T) {
	top := t.TempDir()
	other := filepath.Join(top, "photos")
	_ = os.Mkdir(other, 0o755)
	for _, dir := range []string{top, filepath.Dir(top), filepath.Join(top, ".."), other} {
		if err := dropFolder(top, dir); err == nil {
			t.Errorf("%s was deleted", dir)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("the photos are gone")
	}
}

func TestDue(t *testing.T) {
	b := newBench(t)
	at := time.UnixMilli(1_800_000_000_000)
	b.s.now = func() time.Time { return at }
	set := repoSettings{Hours: 24}
	ago := func(d time.Duration, fails int) repoCopy {
		return repoCopy{ID: "x", TriedAt: at.Add(-d).UnixMilli(), fails: fails}
	}
	for _, c := range []struct {
		c    repoCopy
		want time.Duration
	}{{repoCopy{}, 0}, {ago(time.Hour, 0), 23 * time.Hour}, {ago(25*time.Hour, 0), -time.Hour}, {ago(20*time.Minute, 1), 40 * time.Minute}, {ago(-time.Hour, 0), 0}} {
		if got := b.s.due(c.c, set); got != c.want {
			t.Errorf("%+v: %v", c.c, got)
		}
	}
}
