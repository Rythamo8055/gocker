package gitsrc

import (
	"strings"
	"testing"
)

func FuzzAddressesAndFiles(f *testing.F) {
	f.Add("https://git.example.com/a/b.git")
	f.Add("git@git.example.com:a/b.git")
	f.Add("ssh://git@[::1]:22/a/b")
	f.Add("[submodule \"x\"]\n\tpath = a/b\n\turl = ../c.git\n")
	f.Add("version https://git-lfs.github.com/spec/v1\noid sha256:00\nsize 1\n")
	f.Fuzz(func(t *testing.T, s string) {
		if a, err := parseAddress(s); err == nil {
			if strings.HasPrefix(a.URL, "-") || strings.ContainsAny(a.URL, " \n\x00") {
				t.Errorf("%q becomes %q", s, a.URL)
			}
			if again, err := parseAddress(a.URL); err != nil || again.URL != a.URL {
				t.Errorf("%q becomes %q, and that %q, %v", s, a.URL, again.URL, err)
			}
		}
		parseConf(s)
		parseModules(s)
		parsePointer([]byte(s))
	})
}
