package appfile

import "testing"

func FuzzFiles(f *testing.F) {
	f.Add("name: shop\nport: 3000\nvariables:\n  A: b\n")
	f.Add("apps:\n  - name: x\n    source: git\n")
	f.Add("a: &a [*a, *a]\n")
	f.Fuzz(func(_ *testing.T, s string) {
		_, _ = Parse(s)
		_, _ = ParsePanel(s)
	})
}
