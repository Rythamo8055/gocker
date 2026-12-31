package deploy

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/compose"
	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
)

// A project that ran before Gocker is published from its folder on the machine. Linked to a repository it gets its code
// from there, and new code can go live by itself. Everything else stays: its name, its storage, its networks and the
// folder, in which the files of the repository take their places.

// layer is a driver that lays code into the folder of such a project.
type layer interface {
	// Compare tells which files of the folder are different and would be replaced by the code in dir, and what stays.
	Compare(ctx context.Context, app core.App, dir string) (replaced, left []string, err error)
	// FileOf returns the compose file of a version.
	FileOf(artifact string) (string, error)
}

const compareTime = 5 * time.Minute

var (
	errOnlyOld = core.Conflict("not_taken_over", core.T(
		"Only a project that ran before Gocker took it over can be linked to a repository afterwards. Create other apps from the repository.",
		"Sonradan yalnızca Gocker'ın devraldığı, önceden çalışan bir proje depoya bağlanabilir. Diğer uygulamaları doğrudan depodan oluşturun."))
	errNotLinked = core.Conflict("not_linked", core.T(
		"This app is not linked to a repository.",
		"Bu uygulama bir depoya bağlı değil."))
	errSharedFolder = core.Conflict("shared_folder", core.T(
		"This project lies directly in a folder that the system or a person uses for other things too, so Gocker lays no files there. Move the project into a folder of its own first.",
		"Bu proje, sistemin ya da bir kişinin başka işler için de kullandığı bir klasörün doğrudan içinde duruyor; bu yüzden Gocker oraya dosya koymaz. Önce projeyi kendine ait bir klasöre taşıyın."))
	errComposePlace = core.Bad("composeFile", "bad_compose_file", core.T(
		"Write only the name of the compose file, such as compose.yaml. It has to lie in the folder that you chose, because that folder becomes the folder of the project.",
		"Yalnızca compose dosyasının adını yazın, örneğin compose.yaml. Dosya seçtiğiniz klasörde durmalı, çünkü o klasör projenin klasörü olur."))
)

type repositoryBody struct {
	RepoID      string `json:"repoId"`
	Branch      string `json:"branch"`
	TagPattern  string `json:"tagPattern"`
	RootDir     string `json:"rootDir"`
	ComposeFile string `json:"composeFile"` // in rootDir, "" = the one that the panel holds
	AutoDeploy  *bool  `json:"autoDeploy"`
	Replace     bool   `json:"replace"` // agrees that files on the machine are replaced
}

func (b repositoryBody) link(app core.App, branch string) (core.App, error) {
	if app.CurrentID == "" { // when the first version from the repository fails, there has to be one that gets the folder back
		return app, errNotDeployed
	}
	app.Source, app.RepoID, app.Branch, app.TagPattern, app.RootDir = core.SourceGit, b.RepoID, b.Branch, b.TagPattern, b.RootDir
	if app.Branch == "" {
		app.Branch = branch
	}
	app.AutoDeploy, app.Watch = b.AutoDeploy == nil || *b.AutoDeploy, ""
	app.Compose.File = strings.TrimSpace(b.ComposeFile)
	return app, checkApp(&app)
}

// mayLink checks that somebody may decide where the code of an app comes from.
func mayLink(p *core.Principal, app core.App) error {
	if app.Compose.Project == "" {
		return errOnlyOld
	}
	return onHost(p, app)
}

func (s *Service) putRepository(c *gin.Context) {
	app, p, ok := s.app(c, core.LevelManage)
	if !ok {
		return
	}
	var b repositoryBody
	if !httpx.Bind(c, &b) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), compareTime)
	defer cancel()
	app, left, err := s.linkRepository(ctx, p, app, b)
	var v AppView
	if err == nil {
		v, err = s.view(ctx, p, app)
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"item": v, "left": left, "needsDeploy": true})
}

func (s *Service) linkRepository(ctx context.Context, p *core.Principal, app core.App, b repositoryBody) (now core.App, left []string, err error) {
	if err := mayLink(p, app); err != nil {
		return app, nil, err
	}
	if core.SharedFolder(app.Compose.Folder) {
		return app, nil, errSharedFolder
	}
	branch, err := s.usableRepo(ctx, p, b.RepoID)
	if err != nil {
		return app, nil, err
	}
	want, err := b.link(app, branch)
	if err != nil {
		return app, nil, err
	}
	replaced, left, err := s.wouldReplace(ctx, want)
	if err != nil {
		return app, nil, err
	}
	if len(replaced) > 0 && !b.Replace {
		return app, nil, core.Conflict("files_differ", core.Tf(
			"Files on the machine are not the same as in the repository: %s. When the next version starts, those of the repository take their place, and the ones from here are kept in the folder .gocker/before. If they hold changes that you need, bring them into the repository first.",
			"Makinedeki bazı dosyalar depodakilerle aynı değil: %s. Yeni sürüm başlarken yerlerini depodakiler alır, buradakiler .gocker/before klasöründe saklanır. İhtiyacınız olan değişiklikler varsa önce onları depoya aktarın.", few(replaced)))
	}
	s.saving.Lock()
	defer s.saving.Unlock()
	if now, err = s.st.App(ctx, app.ID); err != nil { // it may have been changed since
		return app, nil, err
	}
	if now, err = b.link(now, branch); err != nil {
		return app, nil, err
	}
	all, err := s.st.Apps(ctx)
	if err != nil {
		return app, nil, err
	}
	for _, a := range all {
		if a.ID != now.ID && a.Source == core.SourceGit && a.Compose.Project != "" && a.ServerID == now.ServerID && overlap(a.Compose.Folder, now.Compose.Folder) {
			return app, nil, core.Conflict("folder_taken", core.Tf(
				"The app “%s” already lays the files of its repository into this folder, or into one above or inside it. Two apps cannot do that.",
				"“%s” uygulaması deposunun dosyalarını zaten bu klasöre ya da onun üstündeki veya içindeki bir klasöre koyuyor. İki uygulama bunu birlikte yapamaz.", a.Name))
		}
	}
	if err := s.st.LinkApp(ctx, now); err != nil {
		return app, nil, err
	}
	s.o.Audit.Record(ctx, p, "app.repository", "app", now.ID, map[string]any{"name": now.Name, "repo": now.RepoID, "branch": now.Branch, "replaced": len(replaced)})
	now, err = s.st.App(ctx, app.ID) // with the name of the repository
	return now, left, err
}

// overlap tells whether two folders are the same or one lies in the other, so that both can hold the same file.
func overlap(a, b string) bool {
	_, below := compose.Within(a, b)
	_, above := compose.Within(b, a)
	return below || above
}

// wouldReplace gets the code and looks what would become of the folder. Nothing is changed by it.
func (s *Service) wouldReplace(ctx context.Context, app core.App) (replaced, left []string, err error) {
	drv, err := s.driver(ctx, app.Place())
	if err != nil {
		return nil, nil, err
	}
	l, ok := drv.(layer)
	if !ok {
		return nil, nil, core.Unavailable("driver_missing", core.T("This machine cannot run this kind of app.", "Bu makine bu tür uygulamaları çalıştıramıyor."))
	}
	dir := filepath.Join(s.o.DataDir, "work", core.NewID("dep")) // so that it is swept up like those of versions
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return nil, nil, err
	}
	defer func() {
		if err := removeTree(dir); err != nil {
			slog.Warn("work folder not removed", "dir", dir, "err", err)
		}
	}()
	branch, sha := app.Branch, ""
	if app.TagPattern != "" {
		tag, commit, err := s.o.Source.NewestTag(ctx, app)
		if err != nil {
			return nil, nil, err
		}
		branch, sha = core.TagRef+tag, commit
	}
	if _, err := s.o.Source.Checkout(ctx, app.RepoID, branch, sha, dir, io.Discard); err != nil {
		return nil, nil, plain(err, "checkout_failed", cannotGetCode)
	}
	if replaced, left, err = l.Compare(ctx, app, dir); err != nil || app.Compose.File == "" {
		return replaced, left, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	text, err := root.ReadFile(filepath.Join(filepath.FromSlash(app.RootDir), app.Compose.File))
	if err != nil {
		return nil, nil, err
	}
	o, err := compose.Peek(text)
	if err != nil {
		return nil, nil, err
	}
	return replaced, left, hasService(o, app.Compose.Service)
}

func (s *Service) deleteRepository(c *gin.Context) {
	app, p, ok := s.app(c, core.LevelManage)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	app, err := s.unlinkRepository(ctx, p, app.ID)
	var v AppView
	if err == nil {
		v, err = s.view(ctx, p, app)
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"item": v})
}

// unlinkRepository lets a project go on with the files that are in its folder now.
func (s *Service) unlinkRepository(ctx context.Context, p *core.Principal, id string) (core.App, error) {
	s.saving.Lock()
	defer s.saving.Unlock()
	l := s.lane(id)
	l.queue.Lock() // nothing sets out meanwhile either
	defer l.queue.Unlock()
	if s.isBusy(l) { // a version from the repository could go live after its compose file was taken over
		return core.App{}, errBusy
	}
	app, err := s.st.App(ctx, id)
	if err != nil {
		return app, err
	}
	if err := mayLink(p, app); err != nil {
		return app, err
	}
	if app.Source != core.SourceGit {
		return app, errNotLinked
	}
	if !app.HoldsCompose() && app.CurrentID != "" { // from now on the panel holds the file, and it must be the one that runs
		text, err := s.liveCompose(ctx, app)
		if err != nil {
			return app, err
		}
		if err := s.st.SetComposeText(ctx, id, text); err != nil {
			return app, err
		}
	}
	app.Source, app.Watch = core.SourceCompose, ""
	if err := checkApp(&app); err != nil {
		return app, err
	}
	if err := s.st.LinkApp(ctx, app); err != nil {
		return app, err
	}
	s.o.Audit.Record(ctx, p, "app.repository.end", "app", id, map[string]any{"name": app.Name})
	return s.st.App(ctx, id)
}

// liveCompose returns the compose file of the version that is live.
func (s *Service) liveCompose(ctx context.Context, app core.App) (string, error) {
	cur, err := s.st.Deployment(ctx, app.CurrentID)
	if err != nil {
		return "", err
	}
	drv, err := s.driver(ctx, app.Place())
	if err != nil {
		return "", err
	}
	l, ok := drv.(layer)
	if !ok {
		return "", errOnlyOld
	}
	return l.FileOf(cur.Artifact)
}

// few names some of many files.
func few(all []string) string {
	const most = 10
	if len(all) > most {
		return strings.Join(all[:most], ", ") + fmt.Sprintf(" (+%d)", len(all)-most)
	}
	return strings.Join(all, ", ")
}
