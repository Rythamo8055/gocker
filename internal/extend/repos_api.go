package extend

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
)

type repoView struct {
	repoSettings
	Usual   string      `json:"usual"`   // the folder when nobody chose one
	Problem core.Text   `json:"problem"` // why nothing can be written there
	Doing   string      `json:"doing"`   // the copy that is being brought up to date
	Waiting int         `json:"waiting"` // how many somebody asked for that have not begun
	Items   []repoCopy  `json:"items"`
	Repos   []connected `json:"repos"`
}

func (s *Service) repoView(ctx context.Context) (v repoView, err error) {
	if v.repoSettings, err = s.repoSettings(ctx); err != nil {
		return v, err
	}
	v.Usual = s.folder("")
	if v.On {
		if e := (*core.Error)(nil); errors.As(s.ready(v.Folder), &e) {
			v.Problem = e.Message
		}
	}
	if v.Items, err = s.copies(ctx, ""); err != nil {
		return v, err
	}
	s.mu.Lock()
	v.Doing, v.Waiting = s.doing, len(s.soon)
	s.mu.Unlock()
	v.Repos, err = s.connected(ctx)
	return v, err
}

func (s *Service) answer(c *gin.Context) {
	v, err := s.repoView(c.Request.Context())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, v)
}

func (s *Service) getRepos(c *gin.Context) { s.answer(c) }

var (
	errHours  = core.Bad("hours", "hours_invalid", core.T("Choose 1, 6, 24 or 168 hours.", "1, 6, 24 ya da 168 saat seçin."))
	errFolder = core.Bad("folder", "folder_invalid", core.T(
		"Enter the whole path of a folder that exists on this machine, and not one inside Gocker's own data folder.",
		"Bu makinede var olan bir klasörün tam yolunu yazın. Gocker'ın kendi veri klasörünün içindeki bir klasör olamaz."))
	errFolderClosed = core.Bad("folder", "folder_locked", core.T(
		"Gocker may not write into this folder. Choose another one, or change its permissions.",
		"Gocker bu klasöre yazamıyor. Başka bir klasör seçin ya da izinlerini değiştirin."))
	errCopyBusy = core.Conflict("copy_busy", core.T(
		"This copy is in use right now. Please try again in a moment.", "Bu kopya şu anda kullanılıyor. Lütfen birazdan yeniden deneyin."))
	errCopyWanted = core.Conflict("copy_wanted", core.T(
		"This repository is still being copied. Take it out of the choice first, then delete its copy.",
		"Bu depo hâlâ kopyalanıyor. Önce seçimden çıkarın, sonra kopyasını silin."))
	errNoCopy = core.Conflict("copy_missing", core.T(
		"There is no copy of this repository yet, or its disk is not connected.", "Bu deponun henüz bir kopyası yok ya da diski bağlı değil."))
	errOff = core.Conflict("extension_off", core.T("Turn this extension on first.", "Önce bu eklentiyi açın."))
)

// takeFolder checks a folder that somebody typed and marks it as the one for the copies.
func (s *Service) takeFolder(typed string) (string, error) {
	if !filepath.IsAbs(typed) || strings.ContainsRune(typed, 0) {
		return "", errFolder
	}
	dir := filepath.Clean(typed)
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", errFolder.With(err)
	}
	own, err := filepath.EvalSymlinks(s.o.DataDir)
	if err != nil {
		return "", err
	}
	if in, err := filepath.Rel(own, real); err == nil && in != ".." && !strings.HasPrefix(in, ".."+string(filepath.Separator)) {
		return "", errFolder
	}
	if fi, err := os.Stat(real); err != nil || !fi.IsDir() {
		return "", errFolder.With(err)
	}
	f, err := os.OpenFile(filepath.Join(dir, folderMark), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return "", errFolderClosed.With(err)
	}
	return dir, f.Close()
}

func (s *Service) putRepos(c *gin.Context) {
	var in struct {
		repoSettings
		RepoIDs []string `json:"repoIds"`
	}
	if !httpx.Bind(c, &in) {
		return
	}
	ctx := context.WithoutCancel(c.Request.Context())
	s.saving.Lock()
	defer s.saving.Unlock()
	old, err := s.repoSettings(ctx)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	set := in.repoSettings
	if !slices.Contains([]int{1, 6, 24, 168}, set.Hours) {
		httpx.Fail(c, errHours)
		return
	}
	if set.Folder = strings.TrimSpace(set.Folder); set.Folder != "" && filepath.Clean(set.Folder) == filepath.Clean(s.folder("")) {
		set.Folder = ""
	}
	if set.Folder != "" && filepath.Clean(set.Folder) != old.Folder { // Gocker will write there
		if s.o.Confirm(c); c.IsAborted() {
			return
		}
		if set.Folder, err = s.takeFolder(set.Folder); err != nil {
			httpx.Fail(c, err)
			return
		}
	} else if set.Folder != "" {
		set.Folder = old.Folder
	}
	if in.RepoIDs == nil {
		in.RepoIDs = []string{}
	}
	if set.On || old.On { // nothing is written down for a choice that was never turned on
		if err := s.arrange(ctx, set, in.RepoIDs); err != nil {
			httpx.Fail(c, err)
			return
		}
	}
	if err := s.st.SetSetting(ctx, settingRepos, set); err != nil {
		httpx.Fail(c, err)
		return
	}
	s.mu.Lock()
	if !set.On {
		clear(s.soon)
	}
	if s.cancel != nil && (!set.On || set.Folder != old.Folder) {
		s.cancel()
	}
	s.mu.Unlock()
	s.o.Audit.Record(ctx, httpx.User(c), "extension.repos.settings", "extension", "repos", map[string]any{"on": set.On, "all": set.All, "hours": set.Hours, "folder": set.Folder})
	s.nudge()
	s.answer(c)
}

func (s *Service) runRepos(c *gin.Context) {
	ctx := c.Request.Context()
	set, err := s.repoSettings(ctx)
	if err == nil && !set.On {
		err = errOff
	}
	if err == nil {
		err = s.ready(set.Folder)
	}
	var list []repoCopy
	if err == nil {
		list, err = s.copies(ctx, `WHERE active=1 AND repo_id IS NOT NULL`)
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.mu.Lock()
	for _, r := range list {
		if r.ID != s.doing {
			s.soon[r.ID] = true
		}
	}
	s.mu.Unlock()
	s.nudge()
	s.answer(c)
}

// taken finds a copy and holds it. The caller releases it.
func (s *Service) taken(c *gin.Context) (r repoCopy, ok bool) {
	id := c.Param("id")
	if !s.hold(id) {
		httpx.Fail(c, errCopyBusy)
		return r, false
	}
	r, err := s.copy(c.Request.Context(), id)
	if err != nil {
		s.release(id)
		httpx.Fail(c, err)
		return r, false
	}
	return r, true
}

func (s *Service) downloadRepo(c *gin.Context) {
	r, ok := s.taken(c)
	if !ok {
		return
	}
	defer s.release(r.ID)
	if _, err := os.Stat(filepath.Join(r.Place, "HEAD")); err != nil {
		httpx.Fail(c, errNoCopy.With(err))
		return
	}
	began := false
	err := s.o.Git.Bundle(c.Request.Context(), r.Place, func() {
		began = true
		s.o.Audit.Record(c.Request.Context(), httpx.User(c), "extension.repos.download", "extension", r.ID, map[string]any{"repo": r.Name})
		c.Header("Content-Type", "application/octet-stream")
		c.Header("Content-Disposition", `attachment; filename="`+plainName(strings.ReplaceAll(r.Name, "/", "-"))+`.bundle"`)
	}, c.Writer)
	if err != nil && began {
		panic(http.ErrAbortHandler) // a file that looks complete would be a lie
	} else if err != nil {
		httpx.Fail(c, err)
	}
}

func (s *Service) deleteRepo(c *gin.Context) {
	r, ok := s.taken(c)
	if !ok {
		return
	}
	defer s.release(r.ID)
	ctx := context.WithoutCancel(c.Request.Context())
	set, err := s.repoSettings(ctx)
	if err == nil && set.On && r.Active && r.RepoID != "" {
		err = errCopyWanted
	}
	if err == nil && r.folder != "" { // a disk that is away would keep files that nobody knows any more
		if _, serr := os.Stat(filepath.Join(s.folder(r.folder), folderMark)); serr != nil {
			err = errFolderGone.With(serr)
		}
	}
	if err == nil {
		err = dropFolder(s.folder(r.folder), r.Place)
	}
	if err == nil {
		_, err = s.st.DB.ExecContext(ctx, `DELETE FROM repo_copies WHERE id=?`, r.ID)
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.o.Audit.Record(ctx, httpx.User(c), "extension.repos.delete", "extension", r.ID, map[string]any{"repo": r.Name})
	s.answer(c)
}

// dropFolder deletes one copy and the folders above it that are empty then. It touches nothing that is no copy.
func dropFolder(top, dir string) error {
	if in, err := filepath.Rel(top, dir); err != nil || !filepath.IsLocal(in) || in == "." {
		return errors.New("the copy lies outside its folder: " + dir)
	}
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, "objects")); err != nil {
		return errNoCopy.With(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		return errFolderWrite.With(err)
	}
	for up := filepath.Dir(dir); up != top && os.Remove(up) == nil; up = filepath.Dir(up) {
	}
	return nil
}
