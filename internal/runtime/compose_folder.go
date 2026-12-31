package runtime

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/boracomet/gocker/internal/compose"
	"github.com/boracomet/gocker/internal/core"
)

// The code of a project that existed before Gocker can come from a repository later on. Its files then go into the
// folder the project always had, because its containers see parts of it. That folder is not ours: what is in no
// repository stays, what is replaced is kept, and a version from before the repository gets everything back as it was.

const (
	ownDir   = ".gocker"                                                          // in that folder: which files are ours, and what stood in their place
	theirDir = "/gocker-folder"                                                   // where the workshop sees that folder while a version is built
	noSum    = "----------------------------------------------------------------" // of a file that was being laid when it was cut off
	manyIn   = 1000                                                               // the script tells no more than that about a folder that stands in the way
)

// spot is what stands at a place in the folder.
type spot struct {
	kind byte   // 'F' a file, 'L' a link, 'D' a folder, 'X' something else
	sum  string // of a file or a link
}

// folder is what the machine has where a version wants to put something.
type folder struct {
	app    string            // whose files lie there now
	by     string            // the version that laid them last
	over   bool              // the machine has had the folder to itself since then
	was    map[string]string // those files, and what they were when we laid them
	is     map[string]spot
	links  []string            // folders of the version, or above our files, that are links here
	inside map[string][]string // what is in a folder that stands where a file belongs
	before map[string]bool     // what we have kept from the time before
}

// version is what the files of a version look like.
type version struct {
	dirs, files []string
	sums        map[string]string
	links       map[string]bool
}

// plan is what has to happen so that the folder holds a version.
type plan struct {
	first, again []string // are kept before they are replaced: from the time before us, and what was changed since
	drop         []string // ours, and no longer needed
	clear        []string // empty folders where a file belongs
	fresh        []string // folders that are new
	lay          []string
	back         []string // kept files that return
	record       map[string]string

	skip     map[string]bool // files and folders of the version that stay out
	replaced []string        // files of the machine that were different
	left     []string        // places where the machine keeps its own
}

func linkSum(target string) string {
	sum := sha256.Sum256([]byte("link " + target))
	return hex.EncodeToString(sum[:])
}

// versionIn reads what the files of a stored version look like.
func versionIn(file string, c contents) (version, error) {
	v := version{dirs: c.dirs, files: c.files, sums: map[string]string{}, links: map[string]bool{}}
	f, zip, err := openPacked(file)
	if err != nil {
		return v, err
	}
	defer f.Close()
	for in := tar.NewReader(zip); ; {
		h, err := in.Next()
		if errors.Is(err, io.EOF) {
			return v, nil
		}
		if err != nil {
			return v, err
		}
		switch h.Typeflag {
		case tar.TypeSymlink:
			v.sums[path.Clean(h.Name)], v.links[path.Clean(h.Name)] = linkSum(h.Linkname), true
		case tar.TypeReg:
			sum := sha256.New()
			if _, err := io.Copy(sum, in); err != nil {
				return v, err
			}
			v.sums[path.Clean(h.Name)] = hex.EncodeToString(sum.Sum(nil))
		}
	}
}

func errInTheWay(name string) error {
	return core.Conflict("in_the_way", core.Tf(
		"In the folder of the project, “%s” is something else than in the repository: a file here and a folder there, or the other way round. Nothing was changed. Rename one of the two.",
		"Projenin klasöründeki “%s” depodakinden farklı türde: birinde dosya, diğerinde klasör. Hiçbir şey değiştirilmedi. İkisinden birinin adını değiştirin.", name))
}

// under tells whether p lies behind a link of the machine, mostly to another disk. We never go there.
func (f folder) under(p string) bool {
	return slices.ContainsFunc(f.links, func(l string) bool { return p == l || strings.HasPrefix(p, l+"/") })
}

// mine tells whether we laid what stands at p. When that was cut off nobody knows, and then it counts as ours: what
// stood there before was kept first.
func (f folder) mine(p string) bool {
	at := f.is[p].sum
	return at != "" && (f.was[p] == at || f.was[p] == noSum)
}

// clears tells whether nothing is left of the folder p when our files go.
func (f folder) clears(p string) bool {
	in := f.inside[p]
	return len(in) < manyIn && !slices.ContainsFunc(in, func(c string) bool { return !f.mine(c) })
}

// given is what the folder looks like when nothing in it counts as ours any more.
func (f folder) given() folder {
	f.app, f.by, f.over, f.was, f.before = "", "", false, nil, nil
	return f
}

// stale tells that the files in it are no longer ours to look after when a version of app starts: another app has laid
// them, or the machine has had the folder to itself since. Only the version that laid them goes on where it was.
func (f folder) stale(app, version string) bool {
	return f.app != "" && (f.app != app || f.over && f.by != version)
}

// solid leaves out the links that we laid ourselves, and what was seen through them: a version has folders there now.
func (f folder) solid() folder {
	f.is = maps.Clone(f.is)
	for _, l := range f.links {
		if f.mine(l) {
			behind := func(p string) bool { return strings.HasPrefix(p, l+"/") }
			maps.DeleteFunc(f.is, func(p string, _ spot) bool { return behind(p) })
			f.links = slices.DeleteFunc(slices.Clone(f.links), func(p string) bool { return p == l || behind(p) })
		}
	}
	return f
}

// keep remembers a file that is about to be replaced.
func (f folder) keep(pl *plan, p string) {
	if f.before[p] || f.was[p] == noSum {
		pl.again = append(pl.again, p)
	} else {
		pl.first = append(pl.first, p)
	}
}

// plan works out how v gets into the folder. What was changed on the machine stays until the repository changes it, too.
func (f folder) plan(v version) (plan, error) {
	pl := plan{record: map[string]string{}, skip: map[string]bool{}}
	f = f.solid()
	for _, d := range v.dirs {
		switch at := f.is[d]; {
		case f.under(d):
			pl.skip[d] = true
			if slices.Contains(f.links, d) {
				pl.left = append(pl.left, d)
			}
		case at.kind == 0 || f.mine(d): // what was ours goes
			pl.fresh = append(pl.fresh, d)
		case at.kind != 'D':
			return pl, errInTheWay(d)
		}
	}
	wanted := map[string]bool{}
	for _, p := range v.files {
		wanted[p] = true
		at, sum := f.is[p], v.sums[p]
		was, ours := f.was[p]
		if f.under(p) {
			pl.skip[p] = true
			continue
		}
		if p == ".env" && at.kind != 0 { // the settings of this machine
			pl.skip[p], pl.left = true, append(pl.left, p)
			if ours {
				pl.record[p] = was
			}
			if was == noSum && at.sum == sum {
				pl.record[p] = sum
			}
			continue
		}
		switch {
		case at.kind == 0:
		case at.kind == 'D':
			if !f.clears(p) {
				return pl, errInTheWay(p)
			}
			pl.clear = append(pl.clear, p)
		case at.kind == 'X':
			return pl, errInTheWay(p)
		case at.kind == 'L' && !ours && !v.links[p]: // somebody has put the file elsewhere
			pl.skip[p], pl.left = true, append(pl.left, p)
			continue
		case ours && at.sum != was && sum == was:
			pl.skip[p], pl.left, pl.record[p] = true, append(pl.left, p), was
			continue
		case at.sum == sum:
			if !ours && !f.before[p] {
				pl.first = append(pl.first, p)
			}
		case !ours || at.sum != was:
			f.keep(&pl, p)
			pl.replaced = append(pl.replaced, p)
		}
		pl.lay, pl.record[p] = append(pl.lay, p), sum
	}
	for _, p := range slices.Sorted(maps.Keys(f.was)) {
		switch at := f.is[p]; {
		case wanted[p] || f.under(p):
		case p == ".env":
			pl.record[p] = f.was[p]
		case at.sum == f.was[p]:
			pl.drop = append(pl.drop, p)
		case f.mine(p):
			pl.again, pl.drop = append(pl.again, p), append(pl.drop, p)
		case at.sum != "":
			pl.left = append(pl.left, p) // it belongs to the machine from now on
		}
	}
	return pl, nil
}

// undo works out how the folder gets back what it held before the first version from a repository.
func (f folder) undo() plan {
	pl := plan{}
	f = f.solid()
	for _, p := range slices.Sorted(maps.Keys(f.was)) {
		switch at := f.is[p]; {
		case at.sum == "" || f.under(p):
		case at.sum == f.was[p]:
			pl.drop = append(pl.drop, p)
		case f.before[p] || f.mine(p):
			pl.again, pl.drop = append(pl.again, p), append(pl.drop, p)
		default:
			pl.left = append(pl.left, p)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(f.before)) {
		_, ours := f.was[p]
		switch at := f.is[p]; {
		case f.under(p): // the machine has moved that folder elsewhere since
			pl.left = append(pl.left, p)
			continue
		case at.kind == 'D' && f.clears(p):
			pl.clear = append(pl.clear, p)
		case at.kind == 'D' || at.kind == 'X':
			pl.left = append(pl.left, p)
			continue
		case at.sum != "" && !ours:
			pl.again = append(pl.again, p)
		}
		pl.back = append(pl.back, p)
	}
	return pl
}

// leave works out what becomes of our files when a version without code starts. One that was made with those that lie
// there goes on with them, and so does every one once the repository is unlinked. Any other one is from before them and
// gets back what stood there.
func (f folder) leave(over string, unlinked bool) (how string, pl plan) {
	if unlinked || f.by == over {
		return "over", plan{}
	}
	if pl = f.undo(); len(pl.back) < len(f.before) { // something else stands there now, so what we have kept stays
		return "own", pl
	}
	return "back", pl
}

// folderScript tells what the folder holds where a version wants to put something, and what we have put there before.
const folderScript = `set -e
W=` + workDir + `
s=` + ownDir + `
say() { printf '%s %s\n' "$1" "$2"; }
cd "$1"
: > $W/was; : > $W/before; : > $W/regular
if [ ! -L $s ] && [ -f $s/files ]; then
  say a "$(head -n 1 $s/app)"
  sed 's/^/w /' $s/files
  cut -c66- $s/files > $W/was
  if [ -d $s/before ]; then (cd $s/before; find . ! -type d) | sed 's|^\./||' > $W/before; sed 's/^/b /' $W/before; fi
fi
while IFS= read -r d; do
  if [ -L "$d" ]; then say l "$d"; elif [ -d "$d" ]; then say D "$d"; elif [ -f "$d" ]; then printf '%s\n' "$d" >> $W/was; elif [ -e "$d" ]; then say X "$d"; fi
done < $W/dirs
sort -u $W/was $W/before | awk -F/ '{ d = ""; for (i = 1; i < NF; i++) { d = d $i; if (!(d in seen)) { seen[d]; print d }; d = d "/" } }' | while IFS= read -r d; do
  if [ -L "$d" ]; then say l "$d"; fi
done
sort -u $W/files $W/was $W/before | while IFS= read -r f; do
  if [ -L "$f" ]; then say k "$(printf 'link %s' "$(readlink "$f")" | sha256sum | cut -c1-64)  $f"
  elif [ -d "$f" ]; then say D "$f"; find "./$f" ! -type d | sed -n '1,1000s|^\./|c |p'
  elif [ -f "$f" ]; then printf '%s\0' "$f" >> $W/regular
  elif [ -e "$f" ]; then say X "$f"; fi
done
if [ -s $W/regular ]; then xargs -0 sha256sum -- < $W/regular > $W/sums; sed 's/^/h /' $W/sums; fi
`

// layScript carries out a plan. What is replaced is kept first, and until everything lies there the old files and the new
// ones count as ours, so that nothing is lost sight of when the machine goes off in the middle of it. Afterwards the
// folder is ours to look after (lay), as it was before us (back), the machine's own until this version starts again
// (over) or the machine's own for good (own). What was changed on the machine is kept in a new place every time: after a
// start that was cut off, the file that stands there is no longer the one that was changed.
const layScript = `set -e
umask 022
W=` + workDir + `
s=` + ownDir + `
cd "$1"
[ ! -L $s ] || rm -f $s
mkdir -p $s; chmod 700 $s
keep() { [ -s "$1" ] || return 0; mkdir -p "$2"; tar -cf $W/kept.tar -T "$1"; tar -xpf $W/kept.tar -C "$2"; rm -f $W/kept.tar; }
free() { p=$1; while [ -e "$p" ]; do p=$p$2; done; printf '%s\n' "$p"; }
keep $W/first $s/before
keep $W/again "$(free "$s/replaced/$3" -again)"
own() { printf '%s\n' "$1" > $s/app.new; mv -f $s/app.new $s/app; }
if [ "$4" = lay ]; then own "$2 $3"; cp $W/both $s/files.new; mv -f $s/files.new $s/files; cat $W/fresh >> $s/dirs; fi
[ ! -s $W/drop ] || tr '\n' '\0' < $W/drop | xargs -0 rm -f --
if [ "$4" = back ] && [ -f $s/dirs ]; then
  sort -ru $s/dirs | while IFS= read -r d; do case "$d/" in */../*) ;; ./*) rmdir "$d" 2>/dev/null || true;; esac; done
fi
while IFS= read -r f; do [ ! -d "$f" ] || find "$f" -depth -type d -exec rmdir {} \; ; done < $W/clear
if [ -s $W/back ]; then (cd $s/before; tar -cf $W/kept.tar -T $W/back); tar -xpf $W/kept.tar; fi
if [ -f $W/tree.tar.gz ]; then
  tar -xzf $W/tree.tar.gz -o --no-same-permissions
  owner=$(ls -nd . | awk '{print $3 ":" $4}')
  [ ! -s $W/laid ] || tr '\n' '\0' < $W/laid | xargs -0 chown -h -- "$owner"
fi
case "$4" in
lay) cp $W/record $s/files.new; mv -f $s/files.new $s/files;;
back) rm -f $s/files $s/app $s/dirs; rm -rf $s/before; rmdir $s 2>/dev/null || true;;
over) own "$2 $3 over";;
own)
  rm -f $s/files $s/app $s/dirs
  if [ -d $s/before ]; then
    mkdir -p $s/replaced
    mv $s/before "$(free "$s/replaced/$3" -before)"
  fi;;
esac
`

// viewScript shows compose the project as it will be: the files of the version, and beside them what only the machine
// has. That part is only linked, so that no build takes the data of the project along; its .env is what compose always
// reads, and what a build in the folder would find.
const viewScript = `set -e
umask 022
W=` + workDir + `
mkdir -p "$1"; cd "$1"
tar -xzf $W/tree.tar.gz -o
if [ -f "$2/.env" ]; then rm -f .env; cp "$2/.env" .env; fi
: > $W/links
{ echo .; cat $W/dirs; } | while IFS= read -r d; do
  [ -d "$2/$d" ] && [ ! -L "$2/$d" ] || continue
  for x in "$2/$d"/* "$2/$d"/.[!.]* "$2/$d"/..?*; do
    n=$d/${x##*/}
    if [ -e "$n" ] || [ -L "$n" ] || [ "$n" = ./.git ] || [ "$n" = "./` + ownDir + `" ]; then continue; fi
    if [ -e "$x" ] || [ -L "$x" ]; then ln -s "$x" "$n"; printf '%s\n' "$n" >> $W/links; fi
  done
done
`

// unlinkScript takes that part away again, but for the files that a build asks for as its secrets. Of a folder with such
// a file only that one stays.
const unlinkScript = `set -e
cd "$1"; shift
while IFS= read -r n; do
  n=${n#./}; to=
  for k in "$@"; do
    if [ "$n" = "$k" ]; then continue 2; fi
    case "$k" in "$n"/*)
      if [ -z "$to" ]; then to=$(readlink "./$n"); rm -f "./$n"; fi
      in=./$k; mkdir -p "${in%/*}"; ln -sf "$to/${k#"$n"/}" "$in";;
    esac
  done
  [ -n "$to" ] || rm -f "./$n"
done < ` + workDir + `/links
`

func (w *workshop) sh(ctx context.Context, what, script string, out, log io.Writer, args ...string) error {
	return w.run(ctx, what, nil, out, log, append([]string{"sh", "-c", script, "sh"}, args...)...)
}

func lines(l []string) []byte {
	if len(l) == 0 {
		return nil
	}
	return []byte(strings.Join(l, "\n") + "\n")
}

// inFolder tells whether a path is a plain one that stays in the folder. A name need not be UTF-8.
func inFolder(p string) bool {
	return p != "." && p != ".." && path.Clean(p) == p && !path.IsAbs(p) && !strings.HasPrefix(p, "../")
}

// readFolder understands the answer of folderScript.
func readFolder(text string) (folder, error) {
	f := folder{was: map[string]string{}, is: map[string]spot{}, inside: map[string][]string{}, before: map[string]bool{}}
	in := ""
	for line := range strings.Lines(text) {
		kind, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		sum, name := "", rest
		if kind == "w" || kind == "h" || kind == "k" {
			escaped := kind == "h" && strings.HasPrefix(rest, `\`)
			rest = strings.TrimPrefix(rest, `\`)
			if len(rest) < len(noSum)+2 {
				return f, fmt.Errorf("the folder says %q", line)
			}
			sum, name = rest[:len(noSum)], rest[len(noSum)+1:]
			if kind != "w" {
				name = name[1:]
			}
			if escaped {
				name = strings.ReplaceAll(name, `\\`, `\`)
			}
		}
		if kind != "a" && !inFolder(name) { // a container of the project could have written our list
			continue
		}
		switch kind {
		case "a":
			f.app, f.by, f.over = owner(name)
		case "w":
			f.was[name] = sum
		case "b":
			f.before[name] = true
		case "l":
			if !slices.Contains(f.links, name) {
				f.links = append(f.links, name)
			}
		case "D":
			f.is[name], in = spot{kind: 'D'}, name
		case "X":
			f.is[name] = spot{kind: 'X'}
		case "c":
			f.inside[in] = append(f.inside[in], name)
		case "h":
			f.is[name] = spot{'F', sum}
		case "k":
			f.is[name] = spot{'L', sum}
		default:
			return f, fmt.Errorf("the folder says %q", line)
		}
	}
	return f, nil
}

// owner understands the line that says whose files lie in the folder.
func owner(line string) (app, by string, over bool) {
	l := append(strings.Fields(line), "", "", "")
	return l[0], l[1], l[2] == "over"
}

// folder looks at the folder of a project, as the workshop sees it at dir.
func (w *workshop) folder(ctx context.Context, dir string, v version, log io.Writer) (folder, error) {
	if err := w.put(ctx, "", note{"dirs", lines(v.dirs)}, note{"files", lines(v.files)}); err != nil {
		return folder{}, err
	}
	var out limited
	err := w.sh(ctx, "looking into the folder", folderScript, &out, log, dir)
	if err == nil && out.over {
		err = errors.New("the folder holds too many files")
	}
	var f folder
	if err == nil {
		f, err = readFolder(out.String())
	}
	if err != nil {
		return f, errWorkshop.With(err)
	}
	return f, nil
}

// orders writes a plan down for layScript.
func orders(how string, f folder, pl plan) []note {
	from := func(l []string) []byte { // so that no name is taken for an option
		out := make([]string, len(l))
		for i, name := range l {
			out[i] = "./" + name
		}
		return lines(out)
	}
	records := func(m map[string]string) []byte {
		var out []string
		for _, name := range slices.Sorted(maps.Keys(m)) {
			out = append(out, m[name]+" "+name)
		}
		return lines(out)
	}
	both := map[string]string{}
	if how == "lay" {
		maps.Copy(both, f.was)
		for _, name := range pl.lay {
			both[name] = noSum
		}
	}
	return []note{{"first", from(pl.first)}, {"again", from(pl.again)}, {"both", records(both)}, {"drop", from(pl.drop)}, {"clear", from(pl.clear)},
		{"back", from(pl.back)}, {"fresh", from(pl.fresh)}, {"laid", from(append(slices.Clone(pl.fresh), pl.lay...))}, {"record", records(pl.record)}}
}

func (w *workshop) carryOut(ctx context.Context, p *project, tree, deployment, how string, f folder, pl plan, log io.Writer) error {
	if err := w.put(ctx, tree, orders(how, f, pl)...); err != nil {
		return err
	}
	if err := w.sh(ctx, "laying the files", layScript, log, log, p.root, p.app.ID, deployment, how); err != nil {
		return errWorkshop.With(err)
	}
	return nil
}

// some names a few of many.
func some(l []string) string {
	if n := len(l) - 20; n > 0 {
		return strings.Join(l[:20], ", ") + fmt.Sprintf(" (+%d)", n)
	}
	return strings.Join(l, ", ")
}

// lay puts the files of a version into the folder of a project that existed before.
func (w *workshop) lay(ctx context.Context, p *project, tree string, c contents, deployment string, log io.Writer) error {
	v, err := versionIn(tree, c)
	if err != nil {
		return err
	}
	f, err := w.folder(ctx, p.root, v, log)
	if err != nil {
		return err
	}
	stale := f.stale(p.app.ID, deployment)
	if stale {
		f = f.given()
	}
	pl, err := f.plan(v)
	if err != nil {
		return err
	}
	if stale {
		if err := w.carryOut(ctx, p, "", deployment, "own", f, plan{}, log); err != nil {
			return err
		}
	}
	if len(pl.skip) > 0 {
		less, err := without(tree, pl.skip)
		if err != nil {
			return err
		}
		defer os.Remove(less)
		tree = less
	}
	if len(pl.left) > 0 {
		fmt.Fprintf(log, "The machine keeps its own: %s\n", some(pl.left))
	}
	if len(pl.replaced) > 0 {
		at := ownDir + "/before"
		if len(pl.again) > 0 {
			at += " and " + ownDir + "/replaced/" + deployment
		}
		fmt.Fprintf(log, "Replaced by the files of the repository: %s\nThe ones from here are kept in %s\n", some(pl.replaced), at)
	}
	return w.carryOut(ctx, p, tree, deployment, "lay", f, pl, log)
}

// leave starts a version without code where our files lie.
func (w *workshop) leave(ctx context.Context, p *project, over string, unlinked bool, deployment string, log io.Writer) error {
	f, err := w.folder(ctx, p.root, version{}, log)
	if err != nil || f.app != p.app.ID {
		return err
	}
	how, pl := f.leave(over, unlinked)
	if how == "over" {
		deployment = f.by
	} else {
		fmt.Fprintln(log, "This version is from before the repository was linked, so the folder gets back the files it had then.")
	}
	return w.carryOut(ctx, p, "", deployment, how, f, pl, log)
}

// laid tells which version of the app has laid files into the folder, "" for none, and whether the machine has had the
// folder to itself since then.
func (w *workshop) laid(ctx context.Context, p *project) (by string, over bool, err error) {
	var out limited
	const script = `if [ ! -L "$1" ] && [ -f "$1/files" ] && [ -f "$1/app" ]; then head -n 1 "$1/app"; fi`
	if err := w.sh(ctx, "looking for our files", script, &out, nil, path.Join(p.root, ownDir)); err != nil {
		return "", false, errWorkshop.With(err)
	}
	app, by, over := owner(out.String())
	if app != p.app.ID {
		return "", false, nil
	}
	return by, over, nil
}

// view lays a version beside what only the machine has, without changing anything on it.
func (w *workshop) view(ctx context.Context, p *project, tree string, c contents, log io.Writer) error {
	if err := w.put(ctx, tree, note{"dirs", lines(c.dirs)}); err != nil {
		return err
	}
	if err := w.sh(ctx, "unpacking", viewScript, log, log, p.root, theirDir); err != nil {
		return errWorkshop.With(err)
	}
	return nil
}

// onlyCode takes away again what a build must not see.
func (w *workshop) onlyCode(ctx context.Context, p *project, f *compose.File, log io.Writer) error {
	args := []string{p.root}
	for _, file := range f.SecretFiles() {
		if rel, ok := compose.Within(p.root, file); ok {
			args = append(args, rel)
		}
	}
	if err := w.sh(ctx, "tidying up", unlinkScript, log, log, args...); err != nil {
		return errWorkshop.With(err)
	}
	return nil
}

// without copies a stored version and leaves files and folders out.
func without(file string, skip map[string]bool) (name string, err error) {
	f, zip, err := openPacked(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	out, err := os.CreateTemp(path.Dir(file), "less-*.tar.gz")
	if err != nil {
		return "", err
	}
	defer func() {
		if err = errors.Join(err, out.Close()); err != nil {
			_ = os.Remove(out.Name())
		}
	}()
	to, _ := gzip.NewWriterLevel(out, gzip.BestSpeed)
	tw := tar.NewWriter(to)
	for in := tar.NewReader(zip); ; {
		h, err := in.Next()
		if errors.Is(err, io.EOF) {
			return out.Name(), errors.Join(tw.Close(), to.Close())
		}
		if err != nil {
			return "", err
		}
		if skip[path.Clean(h.Name)] {
			continue
		}
		if err := tw.WriteHeader(h); err != nil {
			return "", err
		}
		if _, err := io.Copy(tw, in); err != nil {
			return "", err
		}
	}
}

// Compare tells what would become of the folder of a project if the code in dir were laid into it: which of its files
// are different and would be replaced, and where the machine would keep its own. Nothing is changed by it.
func (c *Compose) Compare(ctx context.Context, app core.App, dir string) (replaced, left []string, err error) {
	tree := strings.TrimSuffix(dir, "/") + ".tar.gz"
	defer os.Remove(tree)
	if err := packFolder(ctx, dir, app.RootDir, tree, io.Discard); err != nil {
		return nil, nil, err
	}
	have, err := look(tree)
	if err != nil {
		return nil, nil, err
	}
	if app.Compose.File != "" {
		if _, err := have.findFile("", app.Compose.File); err != nil {
			return nil, nil, err
		}
	}
	v, err := versionIn(tree, have)
	if err != nil {
		return nil, nil, err
	}
	e, panel, err := c.connect(ctx)
	if err != nil {
		return nil, nil, err
	}
	at := app.Compose.Folder
	w, err := c.d.openWorkshop(ctx, e, panel, io.Discard, mount{Type: "bind", Source: at, Target: at, ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	defer w.close(ctx)
	f, err := w.folder(ctx, at, v, io.Discard)
	if err != nil {
		return nil, nil, err
	}
	if f.stale(app.ID, "") {
		f = f.given()
	}
	pl, err := f.plan(v)
	return pl.replaced, pl.left, err
}

// FileOf returns the compose file of a stored version.
func (c *Compose) FileOf(artifact string) (string, error) {
	base, v, err := c.load(artifact)
	if err != nil || v.Text != "" {
		return v.Text, err
	}
	raw, err := readPacked(base+".tar.gz", v.File)
	return string(raw), err
}
