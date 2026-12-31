package deploy

import (
	"context"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

// A project that ran before Gocker gets its code from a repository, and goes back to its folder.
func TestLinkRepository(t *testing.T) {
	w, ctx := newWeb(t), context.Background()
	old := func(a *core.App) {
		a.Compose.Project, a.Compose.Folder, a.Compose.Trusted = "old", "/srv/old", true
	}
	app := w.addShop(old)
	w.addRepo("repo_shop")
	w.git.put("shop/compose.yaml", strings.ReplaceAll(shop, "nginx:1", "nginx:2"), core.Commit{})
	var got core.BuildRequest
	file := ""
	w.drv.with(func() {
		w.drv.build = func(_ context.Context, r core.BuildRequest, _ io.Writer) (string, error) {
			raw, _ := os.ReadFile(filepath.Join(r.Dir, r.App.RootDir, "compose.yaml"))
			got, file = r, string(raw)
			return "compose/" + r.App.ID + "/" + r.DeploymentID, nil
		}
	})
	w.live(app.ID)
	if got.ComposeText != "" || file != shop {
		t.Fatalf("before: %q %q", got.ComposeText, file)
	}
	at := "/apps/" + app.ID + "/repository"
	refused := func(who, method, body, want string) {
		t.Helper()
		if _, code, _ := w.call(who, method, at, body); code != want {
			t.Errorf("%s as %s with %s: %q, want %q", method, who, body, code, want)
		}
		if now, err := w.st.App(ctx, app.ID); err != nil || now.Source != core.SourceCompose || now.RepoID != "" {
			t.Errorf("it is linked after %s: %+v %v", body, now, err)
		}
	}
	const body = `{"repoId":"repo_shop","rootDir":"shop"}`
	fresh := w.addShop(func(a *core.App) { old(a); a.Compose.Project = "fresh" })
	if _, code, _ := w.call("owner", "PUT", "/apps/"+fresh.ID+"/repository", body); code != "not_deployed" {
		t.Errorf("nothing could be brought back when its first version from the repository fails: %q", code)
	}
	w.people["keeper"] = &core.Principal{UserID: "user_keeper", Grants: append(grants(core.GrantApp, "*", core.LevelManage), grants(core.GrantRepo, "*", core.LevelUse)...)}
	w.people["admin"] = &core.Principal{UserID: "user_admin", Caps: []core.Cap{core.CapHostRun}, Grants: append(grants(core.GrantApp, "*", core.LevelManage), grants(core.GrantRepo, "*", core.LevelView)...)}
	refused("dev", "PUT", body, "forbidden")
	refused("keeper", "PUT", body, "forbidden") // whoever writes to the repository gets the machine with it
	refused("admin", "PUT", body, "forbidden")  // may only see the repository
	refused("owner", "DELETE", "", "not_linked")
	refused("owner", "PUT", `{"rootDir":"shop"}`, "missing_repo")
	refused("owner", "PUT", `{"repoId":"repo_shop","rootDir":"../shop"}`, "bad_folder")
	refused("owner", "PUT", `{"repoId":"repo_shop","composeFile":"shop/compose.yaml"}`, "bad_compose_file")
	refused("owner", "PUT", `{"repoId":"repo_shop","branch":"gone"}`, "checkout_failed")
	w.drv.with(func() { w.drv.differ = []string{"compose.yaml", "conf/app.conf"} })
	refused("owner", "PUT", body, "files_differ")

	out := w.ok("owner", "PUT", at, `{"repoId":"repo_shop","rootDir":"shop","replace":true}`)
	if item(out, "item", "source") != "git" || item(out, "item", "branch") != "main" || item(out, "item", "autoDeploy") != true || out["needsDeploy"] != true || len(out["left"].([]any)) != 1 {
		t.Errorf("linked: %v", out)
	}
	if left, err := os.ReadDir(filepath.Join(w.o.DataDir, "work")); err != nil || len(left) != 0 {
		t.Errorf("work left behind: %v %v", left, err)
	}
	// The panel still holds the compose file, and it can be changed here.
	next := strings.ReplaceAll(shop, "nginx:1", "nginx:3")
	w.ok("owner", "PUT", "/apps/"+app.ID+"/compose", `{"text":`+strconv.Quote(next)+`}`)
	d := w.live(app.ID)
	if d.CommitSHA == "" || got.ComposeText != next || got.App.RootDir != "shop" || got.App.Compose.Folder != "/srv/old" {
		t.Errorf("from the repository: %q %q %+v", d.CommitSHA, got.ComposeText, got.App)
	}
	other := w.addShop(func(a *core.App) { old(a); a.Compose.Project = "other" })
	w.live(other.ID)
	if _, code, _ := w.call("owner", "PUT", "/apps/"+other.ID+"/repository", `{"repoId":"repo_shop","rootDir":"shop","replace":true}`); code != "folder_taken" {
		t.Errorf("two apps in one folder: %q", code)
	}
	for folder, taken := range map[string]bool{"/srv/old/api": true, "/srv": true, "/srv/older": false, "/opt/old": false} {
		if overlap("/srv/old", folder) != taken {
			t.Errorf("%s and /srv/old hold the same files: want %v", folder, taken)
		}
	}
	inner := w.addShop(func(a *core.App) { old(a); a.Compose.Project, a.Compose.Folder = "inner", "/srv/old/api" })
	w.live(inner.ID)
	if _, code, _ := w.call("owner", "PUT", "/apps/"+inner.ID+"/repository", `{"repoId":"repo_shop","rootDir":"shop","replace":true}`); code != "folder_taken" {
		t.Errorf("an app in the folder of another one: %q", code)
	}

	// Now the one in the repository counts.
	w.ok("owner", "PATCH", "/apps/"+app.ID, `{"compose":{"file":"compose.yaml"}}`)
	if _, code, _ := w.call("owner", "PUT", "/apps/"+app.ID+"/compose", `{"text":`+strconv.Quote(shop)+`}`); code != "in_repository" {
		t.Errorf("a file that lies in the repository was changed here: %q", code)
	}
	d = w.live(app.ID)
	if got.ComposeText != "" || !strings.Contains(file, "nginx:2") {
		t.Errorf("with its own file: %q %q", got.ComposeText, file)
	}

	// Without the repository it goes on with what runs, not with what the panel held long ago.
	l := w.lane(app.ID)
	w.mu.Lock()
	l.running = &job{}
	w.mu.Unlock()
	if _, code, _ := w.call("owner", "DELETE", at, ""); code != "deploying" {
		t.Errorf("unlinked while a version of the repository is on its way: %q", code)
	}
	w.mu.Lock()
	l.running = nil
	w.mu.Unlock()
	w.ok("owner", "DELETE", at, "")
	now, err := w.st.App(ctx, app.ID)
	w.must(err)
	if now.Source != core.SourceCompose || now.RepoID != "" || now.AutoDeploy || now.RootDir != "" || now.Compose.File != "" || now.Compose.Project != "old" {
		t.Errorf("no longer linked: %+v", now)
	}
	w.live(app.ID)
	if want := "nginx:" + path.Base(d.Artifact); got.ComposeText != "" || !strings.Contains(file, want) {
		t.Errorf("without the repository: %q, want %s", file, want)
	}
}

func TestLinkOnlyOldProjects(t *testing.T) {
	w := newWeb(t)
	w.addRepo("repo_shop")
	body := `{"repoId":"repo_shop","replace":true}`
	for want, app := range map[string]core.App{
		"not_taken_over": w.addShop(nil),
		"shared_folder": w.addShop(func(a *core.App) {
			a.Compose.Project, a.Compose.Folder, a.Compose.Trusted = "old", "/root", true
		}),
	} {
		if _, code, _ := w.call("owner", "PUT", "/apps/"+app.ID+"/repository", body); code != want {
			t.Errorf("%q, want %q", code, want)
		}
	}
}
