// Sign vouches for a published version of Gocker, so that panels install it. It runs on the Mac of a maintainer, because
// the key must not lie at GitHub.
//
//	go run ./scripts/sign new FILE    makes the key, which goes into the keychain of this Mac, and a spare one in FILE
//	go run ./scripts/sign v1.2.3      builds that version here as well, compares, signs and publishes the signature
package main

import (
	"archive/tar"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/boracomet/gocker/internal/update"
)

const (
	repo    = "boracomet/gocker"
	service = "gocker release key"
	account = "gocker"
	sums    = "checksums.txt"
)

func main() {
	var err error
	switch a := os.Args[1:]; {
	case len(a) == 2 && a[0] == "new":
		err = create(a[1])
	case len(a) == 1 && regexp.MustCompile(`^v\d+\.\d+\.\d+$`).MatchString(a[0]):
		err = sign(a[0])
	default:
		err = errors.New("usage: sign new FILE | sign v1.2.3")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "sign:", err)
		os.Exit(1)
	}
}

// create never shows a private key, only where it is.
func create(spare string) error {
	if _, err := key(); err == nil {
		return errors.New("this Mac has a key already")
	}
	f, err := os.OpenFile(spare, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	public := make([]string, 2)
	seeds := make([]string, 2)
	for i := range seeds {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		public[i], seeds[i] = base64.StdEncoding.EncodeToString(pub), base64.StdEncoding.EncodeToString(priv.Seed())
	}
	if _, err := fmt.Fprintf(f, "Spare key for publishing Gocker. Keep it away from this Mac and from the internet.\n%s\n", seeds[1]); err != nil {
		return err
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	c := exec.Command("security", "-i") // from its input, because other programs can see arguments
	c.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -s %q -a %q -w %q\n", service, account, seeds[0]))
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("keychain: %w: %s", err, bytes.ReplaceAll(out, []byte(seeds[0]), []byte("…")))
	}
	if _, err := key(); err != nil {
		return err
	}
	fmt.Printf("The key is in the keychain of this Mac, the spare one in %s.\nPublic keys, which everybody may see:\n%s\n", spare, strings.Join(public, ","))
	return nil
}

func key() (ed25519.PrivateKey, error) {
	out, err := exec.Command("security", "find-generic-password", "-s", service, "-a", account, "-w").Output()
	if err != nil {
		return nil, errors.New("the keychain of this Mac has no key for publishing")
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("what the keychain has is no key for publishing")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func sign(tag string) error {
	private, err := key()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "gocker-sign-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := run(".", "gh", "release", "download", tag, "-R", repo, "-p", sums, "-D", dir); err != nil {
		return err
	}
	list, err := os.ReadFile(filepath.Join(dir, sums))
	if err != nil {
		return err
	}
	if err := compare(dir, tag, string(list)); err != nil {
		return err
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(private, update.Statement(tag, list)))
	public := base64.StdEncoding.EncodeToString(private.Public().(ed25519.PublicKey))
	if update.Signers != "" && !update.Signed(update.Signers, tag, list, sig) {
		return fmt.Errorf("panels do not know this key: %s", public)
	}
	name := filepath.Join(dir, sums+".sig")
	if err := os.WriteFile(name, []byte(sig+"\n"), 0o644); err != nil {
		return err
	}
	if err := run(".", "gh", "release", "upload", tag, name, "-R", repo); err != nil {
		return err
	}
	fmt.Println(tag, "is signed.")
	return nil
}

// compare builds the tag of this checkout and looks whether GitHub published the same. Otherwise the signature would only
// say that the files come from GitHub, which everybody knows.
func compare(dir, tag, list string) error {
	src := filepath.Join(dir, "src")
	if err := unpack(tag, src); err != nil {
		return err
	}
	programs := 0
	for line := range strings.Lines(list) {
		f := strings.Fields(line)
		if len(f) != 2 {
			return fmt.Errorf("not a checksum: %q", line)
		}
		want, name := f[0], strings.TrimPrefix(f[1], "*")
		var file string
		switch p := strings.Split(strings.TrimSuffix(name, ".exe"), "-"); {
		case len(p) == 3 && p[0] == "gocker":
			fmt.Println("building", name)
			file = filepath.Join(dir, "program")
			c := exec.Command("nice", "go", "build", "-p", "2", "-tags=nomsgpack", "-buildvcs=false", "-trimpath", "-ldflags", "-s -w -X main.version="+tag, "-o", file, "./cmd/gocker")
			c.Dir, c.Stdout, c.Stderr = src, os.Stderr, os.Stderr
			c.Env = append(os.Environ(), "GOOS="+p[1], "GOARCH="+p[2], "CGO_ENABLED=0", "GOFLAGS=", "GOMAXPROCS="+fmt.Sprint(min(3, runtime.NumCPU())), "GOWORK=off")
			if err := c.Run(); err != nil {
				return err
			}
			programs++
		case name == "install.sh":
			file = filepath.Join(src, "scripts", name)
		case name == "LICENSE":
			file = filepath.Join(src, name)
		case name == "THIRD_PARTY_LICENSES.txt", name == "gocker.spdx.json": // nothing that runs
			continue
		default:
			return fmt.Errorf("%s is not a file of Gocker", name)
		}
		got, err := sum(file)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("%s at GitHub is not what this source makes, so nothing was signed", name)
		}
	}
	if programs != 8 {
		return fmt.Errorf("%d programs instead of 8", programs)
	}
	return nil
}

// unpack writes the files of a tag as they are in this checkout, not as GitHub has them now.
func unpack(tag, to string) error {
	var out bytes.Buffer
	c := exec.Command("git", "archive", "refs/tags/"+tag)
	c.Stdout, c.Stderr = &out, os.Stderr
	if err := c.Run(); err != nil {
		return err
	}
	if err := os.Mkdir(to, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(to)
	if err != nil {
		return err
	}
	defer root.Close()
	for r := tar.NewReader(&out); ; {
		h, err := r.Next()
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(strings.TrimSuffix(h.Name, "/"), 0o755)
		case tar.TypeReg:
			var f *os.File
			if f, err = root.OpenFile(h.Name, os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
				_, err = io.Copy(f, r)
				err = errors.Join(err, f.Close())
			}
		}
		if err != nil {
			return err
		}
	}
}

func sum(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}

func run(dir, name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Dir, c.Stdout, c.Stderr = dir, os.Stdout, os.Stderr
	return c.Run()
}
