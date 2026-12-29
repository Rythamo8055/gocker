package lang

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Languages beyond the main ones are not part of the program: a panel fetches one when somebody chooses it. The program
// only knows which there are and the checksum of each, so it does not matter where a file comes from. A file of an older
// version stays in use until the new one is here; what it lacks is shown in English.

// Offer is a language that can be fetched.
type Offer struct {
	Language
	Sum string // sha256 of its file, which lies in Folder of the repository
}

// Folder is where the files lie in the repository.
const Folder = "internal/lang/new"

// Most is how large such a file may be.
const Most = 4 << 20

var errOther = errors.New("this is not the file of this version")

// Offers lists them: one per line, the code, its own name and the checksum. scripts/languages/index writes that file.
var Offers = sync.OnceValue(func() []Offer {
	list, _ := files.ReadFile("more.tsv")
	var out []Offer
	for line := range strings.Lines(string(list)) {
		if f := strings.Split(strings.TrimSpace(line), "\t"); len(f) == 3 {
			out = append(out, Offer{Language{f[0], f[1]}, f[2]})
		}
	}
	return out
})

func offer(code string) (Offer, bool) {
	all := Offers()
	i := slices.IndexFunc(all, func(o Offer) bool { return o.Code == code })
	if i < 0 {
		return Offer{}, false
	}
	return all[i], true
}

var here struct {
	sync.RWMutex
	dir  string
	sums map[string]string // the languages that are here, with the checksum of their file
}

// Open says where fetched languages lie, and reads which are there.
func Open(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	sums := map[string]string{}
	for _, e := range entries {
		code, ok := strings.CutSuffix(e.Name(), ".json")
		if _, known := offer(code); !ok || !known {
			continue
		}
		if raw, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil && json.Valid(raw) {
			sums[code] = sum(raw)
		}
	}
	here.Lock()
	here.dir, here.sums = dir, sums
	here.Unlock()
	return nil
}

func sum(raw []byte) string {
	s := sha256.Sum256(raw)
	return hex.EncodeToString(s[:])
}

// Here tells whether a fetched language can be used, and whether its file is the one of this version.
func Here(code string) (ok, current bool) {
	here.RLock()
	s, ok := here.sums[code]
	here.RUnlock()
	o, _ := offer(code)
	return ok, ok && s == o.Sum
}

// Add keeps the file of a language, if it is the one this version was made with.
func Add(code string, raw []byte) error {
	o, ok := offer(code)
	if !ok || sum(raw) != o.Sum || !json.Valid(raw) {
		return errOther
	}
	here.Lock()
	defer here.Unlock()
	if here.dir == "" {
		return errors.New("there is no folder for languages")
	}
	if err := os.MkdirAll(here.dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(here.dir, code+".json")
	if err := os.WriteFile(path+".part", raw, 0o644); err != nil {
		return err
	}
	if err := os.Rename(path+".part", path); err != nil {
		return err
	}
	here.sums[code] = o.Sum
	mu.Lock()
	delete(books, code)
	mu.Unlock()
	return nil
}

func fetched(code string) []byte {
	here.RLock()
	defer here.RUnlock()
	if _, ok := here.sums[code]; !ok {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(here.dir, code+".json"))
	if err != nil {
		return nil
	}
	return raw
}

// Index lists the languages beyond the main ones for the page: code, name, and whether it is here.
func Index() []byte {
	out := [][3]any{}
	for _, o := range Offers() {
		ok, _ := Here(o.Code)
		out = append(out, [3]any{o.Code, o.Name, ok})
	}
	b, _ := json.Marshal(out)
	return b
}
