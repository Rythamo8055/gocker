package lang

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
)

// There are far more languages than anybody reads files of. All but the main ones are packed: only the translations, in
// the order of the English sentences, which every program has already.

type packed struct {
	For    string   `json:"for"` // which sentences these belong to
	Values []string `json:"values"`
}

// Keys returns the English sentences in the order in which languages are packed.
func Keys() []string {
	var book map[string]string
	raw, err := files.ReadFile("de.json")
	if err != nil || json.Unmarshal(raw, &book) != nil {
		return nil
	}
	return slices.Sorted(maps.Keys(book))
}

func mark(keys []string) string {
	sum := sha256.Sum256([]byte(strings.Join(keys, "\x00")))
	return hex.EncodeToString(sum[:8])
}

// Pack makes a language small. What it has no translation for stays English.
func Pack(book map[string]string, keys []string) []byte {
	p := packed{For: mark(keys), Values: make([]string, len(keys))}
	for i, key := range keys {
		p.Values[i] = book[key]
	}
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	e := json.NewEncoder(z)
	e.SetEscapeHTML(false)
	_ = e.Encode(p) // memory takes everything
	_ = z.Close()
	return b.Bytes()
}

// Unpack is the way back.
func Unpack(b []byte, keys []string) (map[string]string, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		return nil, err
	}
	var p packed
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.For != mark(keys) || len(p.Values) != len(keys) {
		return nil, errors.New("it was packed for another version")
	}
	book := make(map[string]string, len(keys))
	for i, key := range keys {
		if p.Values[i] != "" {
			book[key] = p.Values[i]
		}
	}
	return book, nil
}

// more lists the packed languages: one per line, its code, a tab and its own name.
func more() []Language {
	list, err := files.ReadFile("packed/index.tsv")
	if err != nil {
		return nil // built without them
	}
	var out []Language
	for line := range strings.Lines(string(list)) {
		if code, name, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
			out = append(out, Language{code, name})
		}
	}
	return out
}

// Index is the same list for the page.
func Index() []byte {
	out := [][2]string{}
	for _, l := range All[Main:] {
		out = append(out, [2]string{l.Code, l.Name})
	}
	b, _ := json.Marshal(out)
	return b
}
