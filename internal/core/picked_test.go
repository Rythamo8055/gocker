package core

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestPicked(t *testing.T) {
	for _, c := range []struct {
		in   string
		list []string
		has  bool // B
	}{
		{`["*"]`, []string{"*"}, true},
		{`["A","*"]`, []string{"*"}, true},
		{`null`, []string{"*"}, true},
		{`[]`, []string{}, false},
		{`["B","A","B"]`, []string{"A", "B"}, true},
		{`["A","BB"]`, []string{"A", "BB"}, false},
	} {
		var p Picked
		if err := json.Unmarshal([]byte(c.in), &p); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(p.List(), c.list) || p.Has("B") != c.has || p.All() != (c.list != nil && len(c.list) == 1 && c.list[0] == "*") {
			t.Errorf("%s: %q %v", c.in, p, p.List())
		}
		raw, _ := json.Marshal(p)
		var again Picked
		if err := json.Unmarshal(raw, &again); err != nil || again != p {
			t.Errorf("%s became %s", c.in, raw)
		}
	}
}
