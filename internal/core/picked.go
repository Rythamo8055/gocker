package core

import (
	"encoding/json"
	"slices"
	"strings"
)

// Picked says which variables of its project and environment an app gets: all of them, or only those it names. The zero
// value is all of them, as every app had it before somebody could choose. It is one text, so that an App can be compared
// with ==. Outside it is a list, where ["*"] stands for all.
type Picked string

const (
	pickedAll  = "*"
	pickedNone = "-"
)

// Pick makes one from the names in a list.
func Pick(names []string) Picked {
	if slices.Contains(names, pickedAll) {
		return ""
	}
	if len(names) == 0 {
		return pickedNone
	}
	return Picked(strings.Join(slices.Compact(slices.Sorted(slices.Values(names))), ","))
}

// All tells whether nobody chose, so that new variables come along by themselves.
func (p Picked) All() bool { return p == "" }

// List returns the names, or a star for all.
func (p Picked) List() []string {
	switch p {
	case "":
		return []string{pickedAll}
	case pickedNone:
		return []string{}
	}
	return strings.Split(string(p), ",")
}

// Has tells whether the app gets the variable of this name.
func (p Picked) Has(name string) bool { return p.All() || slices.Contains(p.List(), name) }

// MarshalJSON writes the list.
func (p Picked) MarshalJSON() ([]byte, error) { return json.Marshal(p.List()) }

// UnmarshalJSON reads that list, as the command line does. A panel from before says nothing.
func (p *Picked) UnmarshalJSON(b []byte) error {
	var list []string
	if err := json.Unmarshal(b, &list); err != nil {
		return err
	}
	if *p = Pick(list); list == nil {
		*p = ""
	}
	return nil
}
