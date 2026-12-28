package extend

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

// This extension keeps whole repositories on this machine, for the day the account or the Git server is gone. Copies are
// made one after the other. A copy stays when its repository is deleted there or disconnected here; only a person deletes it.

const (
	settingRepos = "extensions.repos"
	folderMark   = ".gocker-repositories" // tells a disk that is not connected from an empty folder
	leastFree    = 1 << 30
	retry        = time.Hour
	tellAfter    = 3 // failures in a row
)

type repoSettings struct {
	On     bool   `json:"on"`
	All    bool   `json:"all"`    // every connected repository, also later ones
	Hours  int    `json:"hours"`  // between two copies
	Folder string `json:"folder"` // "" = the usual one
}

func (s *Service) repoSettings(ctx context.Context) (repoSettings, error) {
	set := repoSettings{All: true, Hours: 24}
	_, err := s.st.Setting(ctx, settingRepos, &set)
	return set, err
}

// repoCopy is one row of repo_copies.
type repoCopy struct {
	ID        string    `json:"id"`
	RepoID    string    `json:"repoId"` // "" = not connected any more
	Name      string    `json:"name"`
	Active    bool      `json:"active"`
	TriedAt   int64     `json:"triedAt"`
	OKAt      int64     `json:"okAt"`
	Error     core.Text `json:"error"`
	Size      int64     `json:"size"`
	Branches  int       `json:"branches"`
	Tags      int       `json:"tags"`
	Kept      int       `json:"kept"`
	Large     bool      `json:"large"`
	Place     string    `json:"place"` // the whole path
	url       string
	folder    string
	path      string
	fails     int
	createdAt int64
}

const copyCols = `id, COALESCE(repo_id,''), name, url, folder, path, active, tried_at, ok_at, error, fails, size, branches, tags, kept, large, created_at`

func (s *Service) copies(ctx context.Context, where string, args ...any) ([]repoCopy, error) {
	rows, err := s.st.DB.QueryContext(ctx, `SELECT `+copyCols+` FROM repo_copies `+where+` ORDER BY name COLLATE NOCASE, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []repoCopy{}
	for rows.Next() {
		var c repoCopy
		var problem string
		if err := rows.Scan(&c.ID, &c.RepoID, &c.Name, &c.url, &c.folder, &c.path, &c.Active, &c.TriedAt, &c.OKAt, &problem, &c.fails, &c.Size, &c.Branches, &c.Tags, &c.Kept, &c.Large, &c.createdAt); err != nil {
			return nil, err
		}
		if problem != "" {
			_ = json.Unmarshal([]byte(problem), &c.Error)
		}
		c.Place = filepath.Join(s.folder(c.folder), filepath.FromSlash(c.path))
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) copy(ctx context.Context, id string) (repoCopy, error) {
	list, err := s.copies(ctx, `WHERE id=?`, id)
	if err == nil && len(list) == 0 {
		err = core.ErrNotFound
	}
	if err != nil {
		return repoCopy{}, err
	}
	return list[0], nil
}

// folder is where the copies lie. The usual one is not written into the rows, because the data folder may move.
func (s *Service) folder(chosen string) string {
	return cmp.Or(chosen, filepath.Join(s.o.DataDir, "repositories"))
}

// connected is a repository of this panel.
type connected struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	url  string
}

func (s *Service) connected(ctx context.Context) ([]connected, error) {
	rows, err := s.st.DB.QueryContext(ctx, `SELECT id, full_name, clone_url FROM repos ORDER BY full_name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []connected{}
	for rows.Next() {
		var r connected
		if err := rows.Scan(&r.ID, &r.Name, &r.url); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// arrange brings the rows in line with what people chose. chosen is nil when only new repositories are looked for.
func (s *Service) arrange(ctx context.Context, set repoSettings, chosen []string) error {
	repos, err := s.connected(ctx)
	if err != nil {
		return err
	}
	have, err := s.copies(ctx, "")
	if err != nil {
		return err
	}
	for _, r := range repos {
		i := slices.IndexFunc(have, func(c repoCopy) bool { return c.RepoID == r.ID })
		if i < 0 { // it may have been disconnected for a while
			i = slices.IndexFunc(have, func(c repoCopy) bool { return c.RepoID == "" && c.url == r.url })
		}
		want := set.All || slices.Contains(chosen, r.ID) || chosen == nil && i >= 0 && have[i].Active && have[i].RepoID != ""
		if i < 0 {
			if !want {
				continue
			}
			c := repoCopy{ID: core.NewID("rc"), RepoID: r.ID, Name: r.Name, url: r.url, folder: set.Folder, path: freePath(have, set.Folder, r)}
			if _, err := s.st.DB.ExecContext(ctx, `INSERT INTO repo_copies (id, repo_id, name, url, folder, path, active, created_at) VALUES (?,?,?,?,?,?,1,?)`, c.ID, r.ID, r.Name, r.url, c.folder, c.path, s.now().UnixMilli()); err != nil {
				return err
			}
			have = append(have, c)
			continue
		}
		c := &have[i]
		if want && c.folder != set.Folder { // it begins again in the new folder
			at := freePath(have, set.Folder, r)
			if _, err := s.st.DB.ExecContext(ctx, `UPDATE repo_copies SET folder=?, path=?, tried_at=0, ok_at=0, error='', fails=0, size=0, branches=0, tags=0, kept=0, large=0 WHERE id=?`, set.Folder, at, c.ID); err != nil {
				return err
			}
			c.folder, c.path = set.Folder, at
		}
		if want != c.Active || c.RepoID != r.ID || c.Name != r.Name || c.url != r.url {
			if _, err := s.st.DB.ExecContext(ctx, `UPDATE repo_copies SET active=?, repo_id=?, name=?, url=? WHERE id=?`, want, r.ID, r.Name, r.url, c.ID); err != nil {
				return err
			}
			c.Active, c.RepoID, c.Name, c.url = want, r.ID, r.Name, r.url
		}
	}
	return nil
}

// freePath finds a readable place for a copy, such as github.com/acme/blog.git, that no other copy has.
func freePath(have []repoCopy, folder string, r connected) string {
	host := r.url
	if _, after, ok := strings.Cut(host, "://"); ok {
		host = after
	}
	if i := strings.IndexAny(host, "/"); i >= 0 {
		host = host[:i]
	}
	if _, after, ok := strings.Cut(host, "@"); ok {
		host = after
	}
	if i := strings.IndexByte(host, ':'); i >= 0 {
		host = host[:i]
	}
	parts := []string{plainName(host)}
	for part := range strings.SplitSeq(r.Name, "/") {
		parts = append(parts, plainName(part))
	}
	base := strings.Join(parts, "/")
	for n := 1; ; n++ {
		at := base + ".git"
		if n > 1 {
			at = base + "-" + strconv.Itoa(n) + ".git"
		}
		if !slices.ContainsFunc(have, func(c repoCopy) bool { return c.folder == folder && strings.EqualFold(c.path, at) }) {
			return at
		}
	}
}

// plainName keeps what is safe in a file name on every system.
func plainName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, s)
	s = strings.Trim(s, ".")
	return cmp.Or(s[:min(len(s), 100)], "x")
}

var (
	errFolderGone = core.Conflict("repo_folder_missing", core.T(
		"The folder for the copies is not there. Is its disk connected? Gocker goes on as soon as it is back.",
		"Kopyaların klasörü yerinde değil. Diski bağlı mı? Geri geldiği anda Gocker devam eder."))
	errFolderWrite = core.Conflict("repo_folder_locked", core.T(
		"Gocker may not write into the folder for the copies. Check its permissions.",
		"Gocker kopyaların klasörüne yazamıyor. Klasörün izinlerini kontrol edin."))
	errNoRoom = core.Conflict("disk_full", core.T(
		"Less than 1 GB is free on the disk with the copies, so Gocker stopped before it is full.",
		"Kopyaların bulunduğu diskte 1 GB’tan az yer kaldı. Gocker disk dolmadan durdu."))
	errOurs = core.T("The copy was not made because of a problem on our side. The details are in Gocker's log.",
		"Bizim tarafımızdaki bir sorun yüzünden kopya alınamadı. Ayrıntılar Gocker günlüğünde.")
)

// ready checks the folder before anything is written. Only the usual one is made when it is missing: a folder on a
// disk that is not connected would otherwise fill the disk of the system.
func (s *Service) ready(chosen string) error {
	dir := s.folder(chosen)
	if chosen == "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return errFolderWrite.With(err)
		}
	} else if _, err := os.Stat(filepath.Join(dir, folderMark)); errors.Is(err, fs.ErrNotExist) {
		return errFolderGone
	} else if err != nil {
		return errFolderWrite.With(err)
	}
	return s.room(dir)
}

func (s *Service) room(dir string) error {
	if free, err := s.free(dir); err != nil {
		return errFolderGone.With(err)
	} else if free < leastFree {
		return errNoRoom
	}
	return nil
}

// hold takes a copy for one use at a time.
func (s *Service) hold(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held[id] {
		return false
	}
	s.held[id] = true
	return true
}

func (s *Service) release(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.held, id)
}

func (s *Service) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run makes the copies until ctx ends. While the extension is off it only waits to be turned on.
func (s *Service) Run(ctx context.Context) {
	pause := time.NewTimer(time.Minute) // the apps come first after a start
	defer pause.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-pause.C:
		}
		next, on := s.round(ctx)
		pause.Stop()
		if on {
			pause.Reset(min(max(next, time.Minute), 10*time.Minute)) // new repositories and a clock that was changed are noticed in time
		}
	}
}

// round makes every copy that is due, and says how long there is nothing to do.
func (s *Service) round(ctx context.Context) (next time.Duration, on bool) {
	next = time.Hour
	set, err := s.repoSettings(ctx)
	if err != nil {
		slog.Error("settings of the repository copies not read", "err", err)
		return next, true
	}
	if !set.On {
		return 0, false
	}
	s.saving.Lock()
	err = s.arrange(ctx, set, nil)
	s.saving.Unlock()
	if err != nil {
		slog.Error("new repositories not noted", "err", err)
	}
	list, err := s.copies(ctx, `WHERE active=1 AND repo_id IS NOT NULL`)
	if err != nil {
		slog.Error("repository copies not read", "err", err)
		return next, true
	}
	var bad []repoCopy
	for _, c := range list {
		wait := s.due(c, set)
		if wait <= 0 {
			done, still := s.renew(ctx, c)
			if !still {
				break
			}
			if wait = s.due(done, set); done.fails == tellAfter {
				bad = append(bad, done)
			}
		}
		next = min(next, wait)
	}
	if len(bad) > 0 && ctx.Err() == nil {
		s.tell(ctx, bad)
	}
	return next, true
}

// due is how long a copy can wait. It is not more than its interval, whatever the clock says.
func (s *Service) due(c repoCopy, set repoSettings) time.Duration {
	s.mu.Lock()
	soon := s.soon[c.ID]
	s.mu.Unlock()
	if soon || c.TriedAt == 0 {
		return 0
	}
	every := time.Duration(max(set.Hours, 1)) * time.Hour
	if c.fails > 0 {
		every = min(every, retry)
	}
	gone := s.now().Sub(time.UnixMilli(c.TriedAt))
	if gone < 0 {
		return 0
	}
	return every - gone
}

// renew brings one copy up to date. still is false when the work was stopped.
func (s *Service) renew(ctx context.Context, c repoCopy) (now repoCopy, still bool) {
	if !s.hold(c.ID) {
		return c, true // somebody downloads it; the next round is a minute away
	}
	defer s.release(c.ID)
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	s.mu.Lock()
	s.doing, s.cancel = c.ID, cancel
	delete(s.soon, c.ID)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.doing, s.cancel = "", nil
		s.mu.Unlock()
	}()
	// The settings may have changed since the round began.
	if row, err := s.copy(ctx, c.ID); err != nil || !row.Active || row.RepoID == "" {
		return c, ctx.Err() == nil
	} else {
		c = row
	}
	if set, err := s.repoSettings(ctx); err != nil || !set.On {
		return c, false
	}
	err := s.ready(c.folder)
	if err == nil {
		m, merr := s.o.Git.Mirror(run, c.RepoID, c.Place, func() error { return s.room(s.folder(c.folder)) })
		if err = merr; err == nil {
			c.Size, c.Branches, c.Tags, c.Kept, c.Large = m.Size, m.Branches, m.Tags, m.Kept, m.Large
		}
	}
	if run.Err() != nil {
		return c, false
	}
	c.TriedAt = s.now().UnixMilli()
	problem := ""
	if err == nil {
		c.OKAt, c.fails, c.Error = c.TriedAt, 0, core.Text{}
	} else {
		slog.Warn("repository not copied", "repo", c.Name, "err", err)
		c.fails, c.Error = c.fails+1, errOurs
		if e := (*core.Error)(nil); errors.As(err, &e) {
			c.Error = e.Message
		}
		b, _ := json.Marshal(c.Error)
		problem = string(b)
	}
	if _, err := s.st.DB.ExecContext(context.WithoutCancel(ctx), `UPDATE repo_copies SET tried_at=?, ok_at=?, error=?, fails=?, size=?, branches=?, tags=?, kept=?, large=? WHERE id=?`, c.TriedAt, c.OKAt, problem, c.fails, c.Size, c.Branches, c.Tags, c.Kept, c.Large, c.ID); err != nil {
		slog.Error("repository copy not noted", "repo", c.Name, "err", err)
	}
	return c, true
}

// tell sends one message for all copies that keep failing, not one for each.
func (s *Service) tell(ctx context.Context, bad []repoCopy) {
	names := make([]string, 0, 5)
	for _, c := range bad[:min(len(bad), 5)] {
		names = append(names, c.Name)
	}
	list := strings.Join(names, ", ")
	if len(bad) > len(names) {
		list += ", …"
	}
	s.o.Notify.Notify(ctx, core.Event{Kind: core.EventBackupFailed, Severity: core.SeverityWarning, Link: "/extensions/repos", Key: "repos",
		Title: core.T("The copy of a repository could not be renewed", "Bir deponun kopyası yenilenemedi"),
		Body: core.Join("\n\n", core.Tf("Gocker tried several times: %s. The copy from before is still there.", "Gocker birkaç kez denedi: %s. Önceki kopya yerinde duruyor.", list),
			bad[0].Error)})
}
