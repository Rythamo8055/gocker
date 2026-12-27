package movein

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

const (
	webID    = "1de08307fc2f6a0a4d5a3a8c9f3bb0d9c7e2f1a0b9c8d7e6f5a4b3c2d1e0f9a8"
	stagedID = "2ab18307fc2f6a0a4d5a3a8c9f3bb0d9c7e2f1a0b9c8d7e6f5a4b3c2d1e0f9a8"
	apiID    = "3cd18307fc2f6a0a4d5a3a8c9f3bb0d9c7e2f1a0b9c8d7e6f5a4b3c2d1e0f9a8"
)

// The same as on a real server, with made-up values.
const routesOfShop = `[
{"name":"shop-web","options":{"hosts":["shop.example.com","www.shop.example.com"],"path_prefixes":["/"],"tls_enabled":true,"tls_certificate_path":"","tls_private_key_path":"","canonical_host":"","acme_directory":"","acme_cache_path":"/home/kamal-proxy/.config/kamal-proxy/certs","strip_prefix":true},"target_options":{"health_check_config":{"path":"/up","port":0}},"active_targets":["1de08307fc2f:3000"],"active_readers":[]},
{"name":"shop-web-staging","options":{"hosts":["own.example.com"],"path_prefixes":["/"],"tls_enabled":true,"tls_certificate_path":"/home/kamal-proxy/.apps-config/shop/tls/web/cert.pem","tls_private_key_path":"/home/kamal-proxy/.apps-config/shop/tls/web/key.pem","strip_prefix":true},"target_options":{"health_check_config":{"path":"/up","port":0}},"active_targets":["2ab18307fc2f:3000"]},
{"name":"api-web","options":{"hosts":["shop.example.com"],"path_prefixes":["/api"],"tls_enabled":false,"strip_prefix":true},"target_options":{"health_check_config":{"path":"/","port":9000}},"active_targets":["3cd18307fc2f:80"]},
{"name":"any-web","options":{"hosts":[""],"path_prefixes":["/"],"strip_prefix":true},"target_options":{"health_check_config":{"path":"/up","port":0}},"active_targets":["any-web-5:80"]},
{"name":"mine","options":{"hosts":["mine.example.com"],"path_prefixes":["/"]},"active_targets":["ffffffffffff:80"]}]`

// kamal is a container of an app as Kamal starts it.
func kamal(service, role, destination, version string, day int, more ...func(*core.Neighbor)) core.Neighbor {
	name := strings.TrimSuffix(service+"-"+role+"-"+destination, "-") + "-" + version
	n := box(name, "registry.example.com/maker/"+service+":"+version, labels("service", service, "role", role, "destination", destination),
		own("KAMAL_CONTAINER_NAME", name, "KAMAL_VERSION", version, "KAMAL_HOST", "203.0.113.5", "KAMAL_DESTINATION", destination))
	n.Networks["kamal"] = "172.18.0.9"
	n.Created = time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC)
	n.Line = []string{"bin/start", "python", "app.py"}
	for _, f := range more {
		f(&n)
	}
	return n
}

func helper(name, image string, more ...func(*core.Neighbor)) core.Neighbor {
	n := box(name, image, append([]func(*core.Neighbor){labels("service", name), own("KAMAL_HOST", "203.0.113.5")}, more...)...)
	n.Networks["kamal"] = "172.18.0.8"
	return n
}

func called(id string) func(*core.Neighbor) { return func(n *core.Neighbor) { n.ID = id } }

func runs(cmd ...string) func(*core.Neighbor) {
	return func(n *core.Neighbor) { n.Command, n.Line = cmd, append([]string{"bin/start"}, cmd...) }
}

func theProxy(more ...func(*core.Neighbor)) core.Neighbor {
	return box("kamal-proxy", "basecamp/kamal-proxy:v0.10.5", append([]func(*core.Neighbor){port("0.0.0.0", 80, 80), port("0.0.0.0", 443, 443), volume("kamal-proxy-config", "/home/kamal-proxy/.config/kamal-proxy")}, more...)...)
}

func shopOfKamal() *oldServer {
	storage := volume("shop_storage", "/app/storage")
	return &oldServer{all: []core.Neighbor{
		theProxy(),
		box("registry", "registry:2"),
		kamal("shop", "web", "", "bbb", 1, stopped, storage),
		kamal("shop", "web", "", "aaa", 2, called(webID), storage, own("DB_HOST", "shop-db", "API_KEY", "made-up-3", "CACHE", "redis://:made-up-2@203.0.113.5:6380/0"),
			bind("/root/.kamal/apps/shop/assets/volumes/web-aaa", "/app/public"), func(n *core.Neighbor) { n.MemoryMB, n.CPUMilli = 200, 500 }),
		kamal("shop", "job", "", "bbb", 1, stopped, storage, runs("python", "app.py", "worker")),
		kamal("shop", "job", "", "aaa", 2, storage, runs("python", "app.py", "it's work")),
		kamal("shop", "cron", "", "aaa", 2, runs("sh", "-c", "(env && cat config/crontab) | crontab - && cron -f")),
		kamal("shop", "web", "staging", "aaa", 2, called(stagedID)),
		kamal("api", "web", "", "ccc", 3, called(apiID)),
		kamal("any", "web", "", "5", 3, called("any-web-5")),
		helper("shop-db", "postgres:17-alpine", own("POSTGRES_USER", "shop", "POSTGRES_DB", "goods", "POSTGRES_PASSWORD", "made-up-1"), bind("/root/shop-db/data", "/var/lib/postgresql/data"),
			bind("/root/shop-db/docker-entrypoint-initdb.d/setup.sql", "/docker-entrypoint-initdb.d/setup.sql")),
		helper("shop-redis", "redis:7-alpine", started("redis-server", "--requirepass", "made-up-2", "--appendonly", "yes"), volume("shop_redis", "/data"), port("0.0.0.0", 6380, 6379)),
		helper("search", "getmeili/meilisearch:v1.12", own("MEILI_MASTER_KEY", "made-up-4"), volume("search", "/meili_data")),
	}, files: map[string]string{
		"id-kamal-proxy:" + kamalState: routesOfShop, "id-shop-db:/docker-entrypoint-initdb.d/setup.sql": "CREATE TABLE goods (id int);",
	}, answer: func(string, string, []string) (string, error) { return "", errors.New("no such folder") }}
}

func readKamal(t *testing.T, s *oldServer) (Reading, map[string]Holding) {
	t.Helper()
	found, err := Find(t.Context(), s)
	if err != nil || len(found) != 1 || found[0].Panel != Kamal || !found[0].Problem.IsZero() || found[0].Version != "" {
		t.Fatalf("%+v %v", found, err)
	}
	r, err := found[0].ReadKamal(t.Context(), s, s.all)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Holding{}
	for _, h := range r.Items {
		by[h.Name] = h
	}
	return r, by
}

func shownDomains(i Item) string {
	var out []string
	for _, d := range i.Domains {
		s := d.Host + d.Path
		if d.HTTPS {
			s += "*"
		}
		if d.Strip {
			s += "-"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestAppsOfKamal(t *testing.T) {
	r, by := readKamal(t, shopOfKamal())
	var order []string
	for _, h := range r.Items {
		if !h.Blocked.IsZero() {
			t.Errorf("%s stays: %s", h.Name, h.Blocked.EN)
		}
		order = append(order, fmt.Sprintf("%s/%s/%s", h.Project, h.Environment, h.Name))
	}
	same(t, "items", strings.Join(order, " "), "shop/production/shop-db shop/production/shop-redis /production/search any/production/any api/production/api shop/production/shop-cron shop/production/shop-job shop/production/shop shop/staging/shop-staging")

	web := by["shop"]
	same(t, "main", web.Main, webID)
	same(t, "old", names(web.Old), "shop-web-aaa shop-web-bbb")
	same(t, "image", web.Image, "registry.example.com/maker/shop:aaa")
	same(t, "env", env(web.Item), "API_KEY=made-up-3* CACHE=redis://:made-up-2@shop-redis:6379/0* DB_HOST=shop-db")
	same(t, "copies", copies(web), "shop_storage>storage")
	same(t, "domains", shownDomains(web.Item), "shop.example.com* www.shop.example.com*")
	if web.App.Port != 3000 || !web.App.Web || web.App.HealthPath != "/up" || web.App.MemoryMB != 200 || web.App.CPUMilli != 500 || web.App.RunCmd != "" || !web.Built || web.First || !web.Unnamed {
		t.Errorf("web: %+v built %v first %v", web.App, web.Built, web.First)
	}
	if !has(web.Notes, "shares the storage /app/storage with shop-job. Here each") {
		t.Errorf("notes of web: %+v", web.Notes)
	}

	job := by["shop-job"]
	same(t, "command", job.App.RunCmd, `exec bin/start python app.py 'it'\''s work'`)
	if job.App.Web || job.App.Port != 0 || len(job.Domains) != 0 || job.Main != "id-shop-job-aaa" || len(job.Old) != 2 {
		t.Errorf("job: %+v, main %s", job.App, job.Main)
	}
	if cron := by["shop-cron"]; !has(cron.Notes, "at fixed times") || !strings.HasSuffix(cron.App.RunCmd, "| crontab - && cron -f'") {
		t.Errorf("cron: %s %+v", cron.App.RunCmd, cron.Notes)
	}
	same(t, "staging", shownDomains(by["shop-staging"].Item), "own.example.com*")
	same(t, "a part of a name", shownDomains(by["api"].Item), "shop.example.com/api-")
	if by["api"].App.Port != 80 || by["api"].App.HealthPath != "" {
		t.Errorf("another port for the check: %+v", by["api"].App)
	}
	if any := by["any"]; !any.App.Web || len(any.Domains) != 0 || !has(any.Notes, "needs a name") {
		t.Errorf("without a name: %+v %+v", any.Domains, any.Notes)
	}

	db := by["shop-db"]
	same(t, "database", env(db.Item), "POSTGRES_DB=goods POSTGRES_USER=shop POSTGRES_PASSWORD=made-up-1*")
	same(t, "its data", copies(db), "/root/shop-db/data>data")
	if db.Kind != KindDatabase || db.Template != "postgresql" || db.Image != "postgres:17-alpine" || db.Built || !db.First || len(db.Files) != 1 || len(db.Old) != 1 {
		t.Errorf("database: %+v", db)
	}
	cache := by["shop-redis"]
	if cache.Kind != KindDatabase || cache.Image != "redis:7-alpine" || !strings.HasSuffix(cache.App.RunCmd, `redis-server --requirepass "$REDIS_PASSWORD" --appendonly yes`) || !has(cache.Notes, "Ports it opened") || has(cache.Notes, "password uses") {
		t.Errorf("cache: %+v", cache.Item)
	}
	if search := by["search"]; search.Kind != KindApp || search.Built || !search.First || env(search.Item) != "MEILI_MASTER_KEY=made-up-4*" {
		t.Errorf("another accessory: %+v", search.Item)
	}
	for _, h := range r.Items {
		for _, n := range h.Notes {
			if strings.Contains(n.EN, "old panel") {
				t.Errorf("%s: Kamal is no panel: %s", h.Name, n.EN)
			}
		}
		if got := h.Held(Kamal); len(got.Paths)+len(got.Volumes) > 0 {
			t.Errorf("%s holds %+v", h.Name, got)
		}
	}
	for _, want := range []string{"several servers", "did not start on this machine: mine (mine.example.com)", "new certificates for these names right after the switch: own.example.com, shop.example.com, www.shop.example.com", "downloaded from registry.example.com later"} {
		if !has(r.Notes, want) {
			t.Errorf("no note about %q: %+v", want, r.Notes)
		}
	}
}

func TestCertificatesOfKamal(t *testing.T) {
	s := shopOfKamal()
	folder := "/home/kamal-proxy/.config/kamal-proxy/certs/"
	put := func(name, a, b string) { s.files["id-kamal-proxy:"+name] = a + b }
	chain, key := certFor(t, 30, "shop.example.com")
	put(folder+"67f2/shop.example.com", string(key), string(chain))
	old, oldKey := certFor(t, 2, "shop.example.com")
	put(folder+"9aaa/shop.example.com", string(oldKey), string(old))
	other, otherKey := certFor(t, 30, "elsewhere.example.com")
	put(folder+"67f2/www.shop.example.com", string(otherKey), string(other))
	mine, mineKey := certFor(t, 30, "own.example.com")
	put("/home/kamal-proxy/.apps-config/shop/tls/web/cert.pem", string(mine), "")
	put("/home/kamal-proxy/.apps-config/shop/tls/web/key.pem", string(mineKey), "")
	s.answer = func(string, string, []string) (string, error) {
		return folder + "67f2/acme_account+key\n" + folder + "9aaa/shop.example.com\n" + folder + "67f2/shop.example.com\n" + folder + "67f2/www.shop.example.com\n", nil
	}
	r, _ := readKamal(t, s)
	if len(r.Certs) != 2 || string(r.Certs["shop.example.com"]) != string(tidyPEM(append(key, chain...))) || string(r.Certs["own.example.com"]) != string(tidyPEM(append(mineKey, mine...))) {
		t.Errorf("%d certificates: %v", len(r.Certs), slices.Sorted(keysOf(r.Certs)))
	}
	if !has(r.Notes, "right after the switch: www.shop.example.com. Until") {
		t.Errorf("%+v", r.Notes)
	}
}

func TestServersOfKamalThatCannotBeTaken(t *testing.T) {
	app := kamal("shop", "web", "", "aaa", 1)
	first := kamal("shop", "web", "", "aaa", 1, labels("traefik.http.routers.shop-web.rule", "PathPrefix(`/`)"))
	inFront := theProxy()
	inFront.Ports = []core.NeighborPort{{HostIP: "0.0.0.0", HostPort: 8080, Port: 80, Protocol: "tcp"}}
	for want, all := range map[string][]core.Neighbor{
		"kamal upgrade":          {box("traefik", "traefik:v2.11"), first},
		"but not its web server": {app},
		"is stopped":             {theProxy(stopped), app},
		"another program stands": {inFront, app},
		"":                       {theProxy(), app, kamal("shop", "web", "", "old", 1, stopped, labels("traefik.http.routers.shop-web.rule", "PathPrefix(`/`)"))},
		"no Kamal":               {box("web", "nginx", labels("service", "web", "role", "web")), box("traefik", "traefik:v3")},
	} {
		found, err := Find(t.Context(), &oldServer{all: all})
		switch {
		case err != nil:
			t.Error(err)
		case want == "no Kamal":
			if len(found) != 0 {
				t.Errorf("taken for Kamal: %+v", found)
			}
		case len(found) != 1 || !strings.Contains(found[0].Problem.EN, want) || (want == "") != found[0].Problem.IsZero():
			t.Errorf("%q: %+v", want, found)
		}
	}
}

func TestRoutesOfKamalThatCannotBeRead(t *testing.T) {
	s := shopOfKamal()
	s.files["id-kamal-proxy:"+kamalState] = "{"
	found, _ := Find(t.Context(), s)
	var known *core.Error
	if _, err := found[0].ReadKamal(t.Context(), s, s.all); !errors.As(err, &known) || known.Code != "kamal_unclear" {
		t.Errorf("%v", err)
	}
}

func TestAccessoriesBecomeOurDatabasesOnlyWithTheirWholeSignIn(t *testing.T) {
	for name, x := range map[string]struct {
		image    string
		env      []string
		template string
	}{
		"postgres, only a password":  {"postgres:17", []string{"POSTGRES_PASSWORD", "x"}, "postgresql"},
		"postgres, password in file": {"postgres:17", []string{"POSTGRES_PASSWORD_FILE", "/run/x"}, ""},
		"mysql with root alone":      {"mysql:8.0", []string{"MYSQL_ROOT_PASSWORD", "x"}, ""},
		"mysql":                      {"mysql:8.0", []string{"MYSQL_ROOT_PASSWORD", "x", "MYSQL_USER", "a", "MYSQL_PASSWORD", "b", "MYSQL_DATABASE", "c"}, "mysql"},
		"mariadb with old names":     {"mariadb:11", []string{"MYSQL_ROOT_PASSWORD", "x", "MYSQL_USER", "a", "MYSQL_PASSWORD", "b", "MYSQL_DATABASE", "c"}, "mariadb"},
		"mongo without a password":   {"mongo:8", nil, ""},
		"from a mirror":              {"mirror.example.com:5000/library/postgres:17@sha256:0123", []string{"POSTGRES_PASSWORD", "x"}, "postgresql"},
		"somebody else's":            {"bitnami/postgresql:17", []string{"POSTGRES_PASSWORD", "x"}, ""},
	} {
		s := &oldServer{all: []core.Neighbor{theProxy(), helper("shop-db", x.image, own(x.env...), volume("db", "/data"))}, files: map[string]string{}}
		_, by := readKamal(t, s)
		if h := by["shop-db"]; h.Template != x.template || !h.First || (x.template == "") != (h.Kind == KindApp) || len(h.Copies) != 1 {
			t.Errorf("%s: %+v", name, h.Item)
		}
	}
}

func TestAddressOfTheMachineInVariables(t *testing.T) {
	s := &oldServer{all: []core.Neighbor{theProxy(), kamal("shop", "web", "", "a", 1, own("DB_HOST", "203.0.113.5", "PUBLIC_IP", "203.0.113.5", "FAR", "203.0.113.50:5432")),
		helper("shop-db", "postgres:17", own("POSTGRES_PASSWORD", "x"), port("0.0.0.0", 5432, 5432))}, files: map[string]string{}}
	_, by := readKamal(t, s)
	same(t, "one", env(by["shop"].Item), "DB_HOST=shop-db FAR=203.0.113.50:5432 PUBLIC_IP=203.0.113.5")
	s.all = append(s.all, helper("shop-redis", "redis:7", port("0.0.0.0", 6379, 6379)))
	_, by = readKamal(t, s)
	if h := by["shop"]; !strings.Contains(env(h.Item), "DB_HOST=203.0.113.5") || !has(h.Notes, "DB_HOST leads to this machine by its address") {
		t.Errorf("which one is meant is not known: %s %+v", env(h.Item), h.Notes)
	}
}
