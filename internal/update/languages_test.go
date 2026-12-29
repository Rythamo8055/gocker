package update

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/gocker/internal/lang"
)

// A language comes from the version that runs, is kept only when it is the published one, and an older one stays in use
// until the new one is here.
func TestLanguages(t *testing.T) {
	file, asked, ref := `{"Save":"Kaydet-xx"}`, 0, ""
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked, ref = asked+1, r.URL.Query().Get("ref")
		if r.URL.Path != "/contents/internal/lang/new/xx.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(file))
	}))
	defer src.Close()
	before := lang.Offers
	offer := func(raw string) {
		lang.Offers = func() []lang.Offer {
			return []lang.Offer{{Language: lang.Language{Code: "xx", Name: "Xx"}, Sum: fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))}}
		}
	}
	dir := filepath.Join(t.TempDir(), "languages")
	t.Cleanup(func() { lang.Offers = before; _ = lang.Open(filepath.Join(t.TempDir(), "none")) })
	offer(file)
	if err := lang.Open(dir); err != nil {
		t.Fatal(err)
	}
	l, ctx := NewLanguages("v1.2.3", src.URL, nil), context.Background()

	if lang.Match("xx") != "" {
		t.Fatal("a language that is not here was offered as if it were")
	}
	if l.fetch(ctx, "yy") == nil || l.fetch(ctx, "../xx") == nil || asked != 0 {
		t.Fatal("GitHub was asked for a language that nobody offers")
	}
	right := file
	file = `{"Save":"something else"}`
	if l.fetch(ctx, "xx") == nil || lang.Match("xx") != "" {
		t.Fatal("a file with another checksum was kept")
	}
	file = right
	if err := l.fetch(ctx, "xx"); err != nil {
		t.Fatal(err)
	}
	if got := lang.Lookup("xx-AB", "Save") + lang.Lookup("xx", "Save"); got != "Kaydet-xx" || ref != "v1.2.3" {
		t.Fatalf("got %q from %q", got, ref)
	}
	n := asked
	if err := l.fetch(ctx, "xx"); err != nil || asked != n {
		t.Fatalf("it was fetched twice: %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Fatalf("left behind: %v", left)
	}

	// The panel starts again as a newer version, whose sentences differ.
	next := `{"Save":"Yeni-xx"}`
	offer(next)
	if err := lang.Open(dir); err != nil {
		t.Fatal(err)
	}
	if ok, current := lang.Here("xx"); !ok || current || lang.Lookup("xx", "Save") != "Kaydet-xx" {
		t.Fatal("the older file is not in use while the new one is on its way")
	}
	file = next
	if err := l.fetch(ctx, "xx"); err != nil || lang.Lookup("xx", "Save") != "Yeni-xx" {
		t.Fatalf("the newer file is not used: %v", err)
	}
}
