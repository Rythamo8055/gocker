// Parts writes the list of everything that is compiled into the programs of a release, in the SPDX format that scanners
// read. It asks the finished programs themselves, so it cannot say anything else than what is in them.
//
//	go run ./scripts/parts v1.2.3 dist/gocker-* > dist/gocker.spdx.json
package main

import (
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type ref struct {
	Category string `json:"referenceCategory"`
	Type     string `json:"referenceType"`
	Locator  string `json:"referenceLocator"`
}

type pack struct {
	ID       string `json:"SPDXID"`
	Name     string `json:"name"`
	Version  string `json:"versionInfo,omitempty"`
	Place    string `json:"downloadLocation"`
	Analyzed bool   `json:"filesAnalyzed"`
	License  string `json:"licenseConcluded"`
	Declared string `json:"licenseDeclared"`
	Rights   string `json:"copyrightText"`
	Refs     []ref  `json:"externalRefs,omitempty"`
	Sums     []sum  `json:"checksums,omitempty"`
}

type sum struct {
	Algorithm string `json:"algorithm"`
	Value     string `json:"checksumValue"`
}

type link struct {
	From string `json:"spdxElementId"`
	Kind string `json:"relationshipType"`
	To   string `json:"relatedSpdxElement"`
}

type doc struct {
	Version   string `json:"spdxVersion"`
	License   string `json:"dataLicense"`
	ID        string `json:"SPDXID"`
	Name      string `json:"name"`
	Namespace string `json:"documentNamespace"`
	Creation  struct {
		Created  string   `json:"created"`
		Creators []string `json:"creators"`
	} `json:"creationInfo"`
	Packages []pack `json:"packages"`
	Links    []link `json:"relationships"`
}

const home = "https://github.com/boracomet/gocker"

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: parts v1.2.3 PROGRAM...")
		os.Exit(2)
	}
	d, err := list(os.Args[1], os.Args[2:], time.Now())
	if err == nil {
		e := json.NewEncoder(os.Stdout)
		e.SetIndent("", " ")
		err = e.Encode(d)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "parts:", err)
		os.Exit(1)
	}
}

func list(version string, programs []string, now time.Time) (doc, error) {
	d := doc{Version: "SPDX-2.3", License: "CC0-1.0", ID: "SPDXRef-DOCUMENT", Name: "gocker-" + version}
	d.Creation.Created, d.Creation.Creators = now.UTC().Format(time.RFC3339), []string{"Tool: gocker-parts"}
	all, parts := sha256.New(), map[string]pack{}
	for _, file := range programs {
		info, err := buildinfo.ReadFile(file)
		if err != nil {
			return d, err
		}
		digest, err := hash(file)
		if err != nil {
			return d, err
		}
		fmt.Fprintln(all, digest)
		p := part("program-"+filepath.Base(file), filepath.Base(file), version)
		p.License, p.Declared = "Apache-2.0", "Apache-2.0"
		p.Place, p.Sums = home+"/releases/download/"+version+"/"+p.Name, []sum{{"SHA256", digest}}
		d.Packages = append(d.Packages, p)
		d.Links = append(d.Links, link{d.ID, "DESCRIBES", p.ID})
		inside := []pack{module("stdlib", strings.TrimPrefix(info.GoVersion, "go"))}
		for _, m := range info.Deps {
			if m.Replace != nil {
				m = m.Replace
			}
			inside = append(inside, module(m.Path, m.Version))
		}
		for _, m := range inside {
			parts[m.ID] = m
			d.Links = append(d.Links, link{p.ID, "CONTAINS", m.ID})
		}
	}
	d.Namespace = home + "/spdx/" + version + "-" + hex.EncodeToString(all.Sum(nil))[:16]
	for _, p := range parts {
		d.Packages = append(d.Packages, p)
	}
	slices.SortFunc(d.Packages, func(a, b pack) int { return strings.Compare(a.ID, b.ID) })
	return d, nil
}

func module(name, version string) pack {
	p := part("module-"+name+"-"+version, name, version)
	p.Refs = []ref{{"PACKAGE-MANAGER", "purl", "pkg:golang/" + name + "@" + version}}
	return p
}

// part has an id of the few characters that the format allows.
func part(id, name, version string) pack {
	id = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
			return r
		}
		return '-'
	}, id)
	return pack{ID: "SPDXRef-" + id, Name: name, Version: version, Place: "NOASSERTION", License: "NOASSERTION", Declared: "NOASSERTION", Rights: "NOASSERTION"}
}

func hash(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
