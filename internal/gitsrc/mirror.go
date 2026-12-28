package gitsrc

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

// A mirror is a whole repository on this machine: every branch and tag with its history. It is a backup, so it never
// loses anything. When a branch is deleted or its history rewritten on the Git server, the mirror follows, and what
// was there before stays under keptRefs.

const (
	mirrorTimeout = 2 * time.Hour
	keptRefs      = "refs/kept/"
	mirrorNotes   = "gocker-before" // the branches and tags before a download that has not ended yet
	manyPacks     = 40              // every download adds one file; so many are put together into one
	tagsPrefix    = "refs/tags/"
)

// Mirror is what a mirror holds after it was brought up to date.
type Mirror struct {
	Branches, Tags int
	Kept           int   // earlier states that only the mirror has
	Size           int64 // bytes on the disk
	Large          bool  // the project keeps large files with Git LFS, and those are not in the mirror
}

// Mirror brings the copy in dir up to date, and makes it when there is none. Only one may run for a folder at a time.
// room is asked again and again whether there is still space.
func (s *Service) Mirror(ctx context.Context, repoID, dir string, room func() error) (m Mirror, err error) {
	row, err := s.repo(ctx, repoID)
	if err != nil {
		return m, err
	}
	r := row.Repo
	token, g, err := s.reach(ctx, r)
	if err != nil {
		return m, err
	}
	if token != "" {
		if r, _, err = s.sameRepo(ctx, r, token); err != nil { // also finds it again after a rename
			s.noteAccount(ctx, r.AccountID, err)
			return m, err
		}
		g = g.as(access{user: "x-access-token", secret: token})
	}
	m, err = g.mirror(ctx, r.CloneURL, dir, room, s.now())
	s.noteAccount(ctx, r.AccountID, err)
	return m, err
}

func (g *gitHost) mirror(ctx context.Context, repoURL, dir string, room func() error, now time.Time) (m Mirror, err error) {
	bin, err := g.findGit()
	if err != nil {
		return m, err
	}
	refs, err := g.refs(ctx, repoURL)
	if err != nil {
		return m, err
	}
	if err := room(); err != nil {
		return m, err
	}
	ctx, cancel := context.WithTimeout(ctx, mirrorTimeout)
	defer cancel()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return m, errDiskWrite.With(err)
	}
	if err := tidyMirror(dir); err != nil {
		return m, errDiskWrite.With(err)
	}
	run, err := g.runner(ctx, bin, refs.URL, dir, bareEnv(g.gitEnv(dir)))
	if err != nil {
		return m, err
	}
	run.conf = append(run.conf, "pack.threads=1", "pack.windowMemory=32m", "core.bigFileThreshold=16m") // slower, and light on the machine
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); errors.Is(err, fs.ErrNotExist) {
		setup := []string{"init", "--quiet", "--bare", "--template="}
		if len(refs.Branches[refs.Default]) == 64 {
			setup = append(setup, "--object-format=sha256")
		}
		// Git usually keeps every branch in a file of its own. Where “fix” and “Fix” are the same file, one of two
		// such branches would be lost; the newer way keeps all of them in one table.
		if folds, err := foldsCase(dir); err != nil {
			return m, errDiskWrite.With(err)
		} else if v, _ := run.output(ctx, "version"); folds && gitAtLeast(v, 2, 45) {
			setup = append(setup, "--ref-format=reftable")
		}
		if _, err := run.output(ctx, setup...); err != nil {
			return m, failed(ctx, err)
		}
	} else if err != nil {
		return m, errDiskWrite.With(err)
	}

	// What is there now is written down first. When this is cut short after the branches have moved, the next time
	// still knows what they were.
	before, err := run.places(ctx, headsPrefix, tagsPrefix)
	if err != nil {
		return m, failed(ctx, err)
	}
	older, err := readPlaces(filepath.Join(dir, mirrorNotes))
	if err != nil {
		return m, errDiskWrite.With(err)
	}
	known := setOf(before)
	for _, p := range older {
		if !known[p] {
			before = append(before, p)
		}
	}
	if err := writePlaces(filepath.Join(dir, mirrorNotes), before); err != nil {
		return m, errDiskWrite.With(err)
	}
	if err := run.watched(ctx, room, "fetch", "--quiet", "--prune", "--force", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--", refs.URL,
		"+"+headsPrefix+"*:"+headsPrefix+"*", "+"+tagsPrefix+"*:"+tagsPrefix+"*"); err != nil {
		return m, failed(ctx, err)
	}
	after, err := run.places(ctx, headsPrefix, tagsPrefix)
	if err != nil {
		return m, failed(ctx, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "reftable")); errors.Is(err, fs.ErrNotExist) {
		if folds, err := foldsCase(dir); err != nil {
			return m, errDiskWrite.With(err)
		} else if folds && clash(refs.Branches, after) {
			return m, errNamesClash
		}
	}
	if err := run.keep(ctx, before, after, now); err != nil {
		return m, failed(ctx, err)
	}
	if err := os.Remove(filepath.Join(dir, mirrorNotes)); err != nil {
		return m, errDiskWrite.With(err)
	}
	if refs.Branches[refs.Default] != "" && checkBranch(refs.Default) == nil { // what a clone of the mirror opens
		if _, err := run.output(ctx, "symbolic-ref", "HEAD", headsPrefix+refs.Default); err != nil {
			return m, failed(ctx, err)
		}
	}
	if packs, _ := filepath.Glob(filepath.Join(dir, "objects", "pack", "*.pack")); len(packs) > manyPacks {
		if err := run.watched(ctx, room, "repack", "-a", "-d", "-q"); err != nil {
			return m, failed(ctx, err)
		}
	}
	for _, p := range after {
		if strings.HasPrefix(p.name, headsPrefix) {
			m.Branches++
		} else {
			m.Tags++
		}
	}
	kept, err := run.places(ctx, keptRefs)
	if err != nil {
		return m, failed(ctx, err)
	}
	m.Kept = len(kept)
	if attrs, err := run.output(ctx, "cat-file", "blob", "HEAD:.gitattributes"); err == nil {
		m.Large = strings.Contains(attrs, "filter=lfs")
	}
	m.Size, err = folderSize(dir)
	if err != nil {
		return m, errDiskWrite.With(err)
	}
	return m, nil
}

var errNamesClash = core.Conflict("branch_names_clash", core.T(
	"Two branches of this repository have names that differ only in upper and lower case, and this disk cannot tell them apart. Install git 2.45 or newer, then delete this copy and let Gocker make it again.",
	"Bu deponun iki dalının adı yalnızca büyük ve küçük harfte ayrılıyor ve bu disk onları ayırt edemiyor. Git 2.45 ya da daha yenisini kurun, sonra bu kopyayı silip Gocker'ın yeniden almasını sağlayın."))

// clash tells whether a branch is missing whose name differs from another one only in upper and lower case.
func clash(there map[string]string, here []place) bool {
	for name := range there {
		same := func(p place) bool { return p.name == headsPrefix+name }
		folded := func(p place) bool { return strings.EqualFold(p.name, headsPrefix+name) }
		if !slices.ContainsFunc(here, same) && slices.ContainsFunc(here, folded) {
			return true
		}
	}
	return false
}

// foldsCase tells whether a file is also found when its name is written in capitals, as on most Macs and on Windows.
func foldsCase(dir string) (bool, error) {
	name := filepath.Join(dir, "gocker-case")
	if err := os.WriteFile(name, nil, 0o600); err != nil {
		return false, err
	}
	_, err := os.Stat(filepath.Join(dir, "GOCKER-CASE"))
	return err == nil, os.Remove(name)
}

// bareEnv leaves out the folder for the files of a project, which a mirror does not have.
func bareEnv(env []string) []string {
	return slices.DeleteFunc(env, func(v string) bool { return strings.HasPrefix(v, "GIT_WORK_TREE=") })
}

// place is where a branch or a tag points to.
type place struct{ name, sha string }

func setOf(list []place) map[place]bool { // a large project has many thousands
	m := make(map[place]bool, len(list))
	for _, p := range list {
		m[p] = true
	}
	return m
}

func (r gitRun) places(ctx context.Context, under ...string) ([]place, error) {
	cmd := r.command(ctx, append([]string{"for-each-ref", "--format=%(objectname) %(refname)"}, under...)...)
	var errs capped
	cmd.Stderr = &errs
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	list, rerr := parsePlaces(out)
	if err := errors.Join(rerr, cmd.Wait()); err != nil {
		return nil, errors.Join(err, errors.New(errs.String()))
	}
	return list, nil
}

func parsePlaces(in io.Reader) (list []place, err error) {
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		sha, name, ok := strings.Cut(lines.Text(), " ")
		if !ok || !validSHA(sha) || !strings.HasPrefix(name, "refs/") {
			return nil, errors.New("a list of branches cannot be read")
		}
		list = append(list, place{name, sha})
	}
	return list, lines.Err()
}

func readPlaces(path string) ([]place, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	defer f.Close()
	return parsePlaces(f)
}

// writePlaces replaces the file as a whole, so that it is never half written.
func writePlaces(path string, list []place) error {
	var b strings.Builder
	for _, p := range list {
		b.WriteString(p.sha + " " + p.name + "\n")
	}
	f, err := os.OpenFile(path+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(b.String())
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// keep gives a name to everything that no branch or tag leads to any more, so that git never throws it away.
func (r gitRun) keep(ctx context.Context, before, after []place, now time.Time) error {
	var lost []place
	still := setOf(after)
	for _, p := range before {
		if still[p] {
			continue
		}
		if strings.HasPrefix(p.name, headsPrefix) { // most branches only went on, or were merged
			if found, err := r.output(ctx, "for-each-ref", "--count=1", "--format=x", "--contains="+p.sha, headsPrefix, tagsPrefix); err != nil {
				return err
			} else if found != "" {
				continue
			}
		}
		lost = append(lost, p)
	}
	if len(lost) == 0 {
		return nil
	}
	var orders strings.Builder
	for i, p := range lost {
		under := now.UTC().Format("2006-01-02-150405") + "/"
		if slices.ContainsFunc(lost[:i], func(q place) bool { return q.name == p.name }) { // from a download that was cut short
			under += p.sha[:12] + "/"
		}
		orders.WriteString("update " + keptRefs + under + strings.TrimPrefix(p.name, "refs/") + " " + p.sha + "\n")
	}
	cmd := r.command(ctx, "update-ref", "--stdin")
	cmd.Stdin = strings.NewReader(orders.String())
	var errs capped
	cmd.Stderr = &errs
	if err := cmd.Run(); err != nil {
		return errors.Join(err, errors.New(errs.String()))
	}
	return nil
}

// tidyMirror removes what a git that was ended in the middle left behind: half a download, and locks that would stop
// every later one. Nobody else works in this folder.
func tidyMirror(dir string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		in, _ := filepath.Rel(dir, path)
		objects := strings.HasPrefix(filepath.ToSlash(in), "objects/")
		if objects && strings.HasPrefix(d.Name(), "tmp_") || !objects && strings.HasSuffix(d.Name(), ".lock") {
			return os.Remove(path)
		}
		return nil
	})
}

func folderSize(dir string) (n int64, err error) {
	err = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		fi, err := d.Info()
		if err == nil {
			n += fi.Size()
		}
		return err
	})
	return n, err
}

// Bundle writes a mirror as one file that every git can clone from. begin is called right before the first byte.
func (s *Service) Bundle(ctx context.Context, dir string, begin func(), out io.Writer) error {
	bin, err := s.git.findGit()
	if err != nil {
		return err
	}
	run := gitRun{bin: bin, dir: dir, conf: append(gitConfig(nil, nil), "pack.threads=1", "pack.windowMemory=32m"), env: bareEnv(s.git.gitEnv(dir))}
	if found, err := run.output(ctx, "for-each-ref", "--count=1", "--format=x"); err != nil {
		return failed(ctx, err)
	} else if found == "" {
		return errRepoEmpty
	}
	var errs capped
	cmd := run.command(ctx, "bundle", "create", "--quiet", "-", "--all")
	cmd.Stdout, cmd.Stderr = out, &errs
	begin()
	if err := cmd.Run(); err != nil {
		return errGitFailed.With(errors.Join(err, errors.New(errs.String())))
	}
	return nil
}
