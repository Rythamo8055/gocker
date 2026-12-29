// Index writes internal/lang/more.tsv: the languages of internal/lang/new with the checksum of each file. Run it from the
// top of the repository after one of them changed.
package main

import (
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/gocker/internal/lang"
)

func main() {
	list, err := os.ReadFile("scripts/languages/languages.tsv") // code, English name, own name, "rtl"
	if err != nil {
		log.Fatal(err)
	}
	out := ""
	for line := range strings.Lines(string(list)) {
		f := strings.Split(strings.TrimRight(line, "\n"), "\t")
		if len(f) < 3 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(lang.Folder, f[0]+".json"))
		if os.IsNotExist(err) {
			continue // not translated yet
		}
		if err != nil {
			log.Fatal(err)
		}
		out += fmt.Sprintf("%s\t%s\t%x\n", f[0], f[2], sha256.Sum256(raw))
	}
	if err := os.WriteFile("internal/lang/more.tsv", []byte(out), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Println(strings.Count(out, "\n"), "languages")
}
