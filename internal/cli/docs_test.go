package cli

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestCommandLineGuideListsJSONCommands(t *testing.T) {
	data, err := os.ReadFile("../../docs/guide/command-line.md")
	if err != nil {
		t.Fatalf("read command-line guide: %v", err)
	}
	doc := string(data)
	start := strings.Index(doc, "### Commands with `--json`")
	if start < 0 {
		t.Fatal("missing '### Commands with `--json`' section in docs/guide/command-line.md")
	}
	section := doc[start:]
	if end := strings.Index(section, "\n## "); end > 0 {
		section = section[:end]
	}

	for _, c := range commands() {
		hasJSON := slices.ContainsFunc(c.options, func(o option) bool { return o.name == "json" })
		if !hasJSON {
			continue
		}
		marker := "| `" + c.name + "` |"
		if !strings.Contains(section, marker) {
			t.Errorf("command %q supports --json but is missing %q in docs/guide/command-line.md", c.name, marker)
		}
	}
}
