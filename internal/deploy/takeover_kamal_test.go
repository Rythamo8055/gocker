package deploy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/movein"
)

// newKamalConversion is a server with an app of Kamal behind a name, and another one behind a part of the same name.
func newKamalConversion(t *testing.T) *conversion {
	c := newConversion(t)
	name := func(host, path string, strip bool) []core.Domain {
		return []core.Domain{{Host: host, Path: path, Strip: strip}}
	}
	app := func(id, title string, first bool, d []core.Domain, env ...core.EnvVar) movein.Holding {
		h := movein.Holding{Item: movein.Item{ID: id, Kind: movein.KindApp, Name: title, Project: "shop", Host: title, Source: core.SourceImage, Image: "registry.example.com/shop:aaa", First: first, Unnamed: !first,
			App: core.App{Driver: core.DriverDocker, Port: 80, Web: len(d) > 0}, Domains: d, Env: env}, Main: "c-" + title, Built: true}
		if !first {
			h.Host = "shop-" + title
		}
		return h
	}
	c.all = []movein.Holding{
		app("1", "db", true, nil),
		app("2", "api", false, name("shop.example.com", "/api", true)),
		app("3", "web", false, name("shop.example.com", "", false), core.EnvVar{Key: "DB_HOST", Value: "db"}, core.EnvVar{Key: "KIND", Value: "db"}, core.EnvVar{Key: "TITLE", Value: "shop-web"}),
		app("4", "alone", false, name("only.example.com", "/admin", true)),
		app("5", "job", false, nil),
	}
	c.taken.state = &takeState{Panel: movein.Kamal, Phase: takePreparing, Items: []*takeItem{}, Fronts: []oldPart{{ID: "c-proxy", Name: "kamal-proxy", Running: true, Restart: "unless-stopped"}}}
	for _, h := range c.all {
		c.taken.state.Items = append(c.taken.state.Items, &takeItem{ID: h.ID, Kind: h.Kind, Name: h.Name, First: h.First, Built: h.Built, Status: itemWaiting, Main: h.Main,
			Old: []oldPart{{ID: h.Main, Name: "shop-" + h.Name + "-aaa", Running: true, Restart: "unless-stopped"}}})
	}
	return c
}

func (c *conversion) runAll() {
	choice := map[string]takeChoice{}
	for _, h := range c.all {
		choice[h.ID] = takeChoice{ID: h.ID}
	}
	c.prepareTakeover(c.p, c.found, c.all, choice, nil)
}

func TestConversionOfKamal(t *testing.T) {
	ctx, c := context.Background(), newKamalConversion(t)
	c.must(c.st.CreateApp(ctx, core.App{ID: "app_before", Name: "Db", Slug: "db", Driver: core.DriverDocker, Source: core.SourceImage, Image: "x", Desired: core.StateStopped}, nil, nil))
	c.runAll()
	st := c.taken.state
	if st.Phase != takeLive {
		t.Fatalf("phase %s: %q", st.Phase, c.why())
	}
	last := -1
	for _, step := range []string{"rest c-job", "rest c-web", "rest c-db", "rest c-proxy"} { // the worker goes while the sites are still up
		at := c.at(step)
		if at <= last {
			t.Errorf("%q comes at %d, not after %d: %q", step, at, last, c.town.steps())
		}
		last = at
	}
	// The name of the accessory is taken by an app that was here before.
	db, err := c.st.App(ctx, st.Items[0].AppID)
	c.must(err)
	web, err := c.st.Env(ctx, st.Items[2].AppID)
	c.must(err)
	got := map[string]string{}
	for _, v := range web {
		got[v.Key] = v.Value
	}
	if db.Slug != "db-2" || got["DB_HOST"] != "db-2" || got["KIND"] != "db" || got["TITLE"] != "shop-web" {
		t.Errorf("slug %s, variables %v", db.Slug, got)
	}
	if n := st.Items[0].Notes; len(n) != 1 || !strings.Contains(n[0].EN, "reach it as “db-2”") {
		t.Errorf("notes of the accessory: %+v", n)
	}
	names := func(i int) (out []string) {
		all, err := c.st.Domains(ctx, st.Items[i].AppID)
		c.must(err)
		paths, err := c.st.Paths(ctx, st.Items[i].AppID)
		c.must(err)
		for _, d := range append(all, paths...) {
			if d.AppID == st.Items[i].AppID {
				out = append(out, fmt.Sprintf("%s%s %v", d.Host, d.Path, d.Strip))
			}
		}
		return out
	}
	if a, w, o := names(1), names(2), names(3); !slices.Equal(a, []string{"shop.example.com/api true"}) || !slices.Equal(w, []string{"shop.example.com false"}) || !slices.Equal(o, []string{"only.example.com false", "only.example.com/admin true"}) {
		t.Errorf("addresses: api %q, web %q, alone %q", a, w, o)
	}
	if d := st.Items[1].Domains; len(d) != 1 || d[0].Path != "/api" {
		t.Errorf("what is checked: %+v", d)
	}
	if n := st.Items[3].Notes; len(n) != 1 || !strings.Contains(n[0].EN, "Now all of the name leads to this app") {
		t.Errorf("notes: %+v", n)
	}

	c.lookAround(ctx)
	all := st.commands()
	if len(all) != 1 || !strings.HasPrefix(all[0]["command"].(string), "sudo docker rm -f kamal-proxy shop-alone-aaa") {
		t.Errorf("commands: %v", all)
	}
	c.town.noMounts = errors.New("gone")
	c.lookAround(ctx)
	if keep := st.keep(); len(keep) != 0 {
		t.Errorf("there is no folder to keep: %q", keep)
	}
}

func TestKamalComesBack(t *testing.T) {
	c := newKamalConversion(t)
	c.runAll()
	c.giveBack(nil)
	last := -1
	for _, step := range []string{"wake c-proxy unless-stopped", "wake c-db unless-stopped", "wake c-web unless-stopped"} {
		at := c.at(step)
		if at <= last {
			t.Errorf("%q comes at %d, not after %d: %q", step, at, last, c.town.steps())
		}
		last = at
	}
	here, err := c.drv.List(context.Background())
	c.must(err)
	if c.taken.state.Phase != takeReturned || slices.ContainsFunc(here, func(i core.Instance) bool { return i.Running }) {
		t.Errorf("phase %s, here %+v", c.taken.state.Phase, here)
	}
}

// Kamal builds on the computer of a person, so somebody has to say where the code of the next versions is.
func TestNextVersionsOfKamalComeFromARepository(t *testing.T) {
	ctx, c := context.Background(), newKamalConversion(t)
	c.addRepo("repo_shop")
	c.p.Grants = grants(core.GrantRepo, "repo_shop", core.LevelUse)
	choice := map[string]takeChoice{}
	for _, h := range c.all {
		choice[h.ID] = takeChoice{ID: h.ID}
	}
	choice["3"] = takeChoice{ID: "3", RepoID: "repo_shop"}
	c.prepareTakeover(c.p, c.found, c.all, choice, nil)
	if c.taken.state.Phase != takeLive {
		t.Fatalf("phase %s: %q", c.taken.state.Phase, c.why())
	}
	for i, want := range map[int]string{1: core.SourceImage, 2: core.SourceGit} {
		a, err := c.st.App(ctx, c.taken.state.Items[i].AppID)
		c.must(err)
		if a.Source != want || (want == core.SourceGit) != (a.RepoID == "repo_shop" && a.Branch == "main") {
			t.Errorf("%s comes from %q, repository %q, branch %q", a.Name, a.Source, a.RepoID, a.Branch)
		}
	}
	if c.at("adopt c-web") < 0 {
		t.Errorf("the version that ran comes along all the same: %q", c.town.steps())
	}
}
