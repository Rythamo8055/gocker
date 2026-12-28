// Pack puts the languages of internal/lang/new into internal/lang/packed, from where they go into the program. Run it from
// the top of the repository.
package main

import (
	"encoding/json"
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
	keys, index, size := lang.Keys(), "", 0
	for line := range strings.Lines(string(list)) {
		f := strings.Split(strings.TrimRight(line, "\n"), "\t")
		if len(f) < 3 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("internal/lang/new", f[0]+".json"))
		if os.IsNotExist(err) {
			continue // not translated yet
		}
		var book map[string]string
		if err == nil {
			err = json.Unmarshal(raw, &book)
		}
		b := lang.Pack(book, keys)
		if err == nil {
			err = os.WriteFile(filepath.Join("internal/lang/packed", f[0]+".gz"), b, 0o644)
		}
		if err != nil {
			log.Fatal(f[0], ": ", err)
		}
		index += f[0] + "\t" + f[2] + "\n"
		size += len(b)
	}
	if err := os.WriteFile("internal/lang/packed/index.tsv", []byte(index), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%d languages, %d KB\n", strings.Count(index, "\n"), size/1024)
}
