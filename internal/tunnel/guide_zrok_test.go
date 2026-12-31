package tunnel

import (
	"strings"
	"testing"
)

func TestZrokGuide(t *testing.T) {
	p := newPanel(t, "127.0.0.1:9000")
	body := string(p.ok("GET", "/tunnel/guide?method=zrok&os=linux", nil, nil))
	if !strings.Contains(body, "http://gocker.localhost:9000") {
		t.Error(body)
	}
	for _, host := range append(serverOSs, osAlpine) {
		for _, os := range allOS {
			where := "zrok on " + host + " for " + os
			g := p.s.zrokGuide(host, os)
			checkSteps(t, where, g.Steps)
			text := flat(t, g.Steps)
			if host == osFreeBSD { // zrok has no program for it
				if len(g.Steps) != 1 || strings.Contains(text, "zrok2 ") {
					t.Errorf("%s: %s", where, text)
				}
				continue
			}
			for _, want := range []string{
				"zrok2 create share --backend-mode tcpTunnel --share-token my-panel",
				"zrok2 share private 127.0.0.1:9000 --share-token my-panel",
				"zrok2 create name my-panel-web",
				"zrok2 share public http://127.0.0.1:9000 --name-selection public:my-panel-web",
				"Names the panel answers to",
			} {
				if !strings.Contains(text, want) {
					t.Errorf("%s: %q is missing", where, want)
				}
			}
			// zrok refuses the mode together with the name of a share that exists already.
			for _, s := range g.Steps {
				for _, c := range s.Commands {
					if strings.HasPrefix(c.Command, "zrok2 share private") && strings.Contains(c.Command, "backend-mode") {
						t.Errorf("%s: %s", where, c.Command)
					}
				}
			}
			at := func(s string) int { return strings.Index(text, s) }
			if private, twoStep, public, name := at("zrok2 share private"), at("two-step sign-in first"), at("zrok2 share public"), at("Names the panel answers to"); private > twoStep || twoStep > public || public > name {
				t.Errorf("%s: wrong order", where)
			}
			program := os == osLinux || os == osMac || os == osWindows
			if strings.Contains(text, "zrok2 access private my-panel --bind 127.0.0.1:9000") != program {
				t.Errorf("%s: the way from the device", where)
			}
			// How zrok is installed stands on its own pages, one for each system.
			page := map[string]string{osLinux: "linux", osMac: "macos", osWindows: "windows"}[os]
			if program && !strings.Contains(text, zrokDocs+"how-tos/install/"+page) || !strings.Contains(text, zrokDocs+"get-started") {
				t.Errorf("%s: the pages of zrok are missing", where)
			}
			for _, never := range []string{"curl", "tar -xf", "releases/", "zrok2 enable"} {
				if strings.Contains(text, never) {
					t.Errorf("%s: %q belongs to the pages of zrok", where, never)
				}
			}
			if strings.Contains(text, "enable-linger") != (host == osLinux) {
				t.Errorf("%s: signing out", where)
			}
		}
	}
}
