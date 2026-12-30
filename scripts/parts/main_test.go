package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// The test program itself is a program with parts in it.
func TestList(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	d, err := list("v1.2.3", []string{self}, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	ids, stdlib := map[string]bool{d.ID: true}, false
	for _, p := range d.Packages {
		if ids[p.ID] || strings.ContainsAny(p.ID, "/_@+ ") {
			t.Errorf("the id %q is there twice or not allowed", p.ID)
		}
		ids[p.ID] = true
		stdlib = stdlib || p.Name == "stdlib" && p.Version != ""
	}
	for _, l := range d.Links {
		if !ids[l.From] || !ids[l.To] {
			t.Errorf("%+v points at something that is not in the list", l)
		}
	}
	if !stdlib || len(d.Links) < 2 {
		t.Errorf("%+v", d)
	}
}
