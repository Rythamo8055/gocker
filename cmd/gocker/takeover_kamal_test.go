package main

import (
	"bytes"
	"crypto/tls"
	"encoding/pem"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/gocker/internal/config"
)

const kamalCerts = "/var/lib/docker/volumes/kamal-proxy-config/_data/certs/"

// role is the running container of a role in Kamal.
func (o *oldPanel) role(service, role, destination string) string {
	o.Helper()
	ids := strings.Fields(o.sh("docker", "ps", "-q", "--no-trunc", "--filter", "label=service="+service, "--filter", "label=role="+role, "--filter", "label=destination="+destination))
	if len(ids) != 1 {
		o.Fatalf("%d containers of %s %s %s run in Kamal", len(ids), service, role, destination)
	}
	return ids[0]
}

// ask gets a page of a name over plain HTTP.
func ask(host, path string) (int, string) {
	req, _ := http.NewRequest("GET", "http://127.0.0.1:80"+path, nil)
	req.Host = host
	res, err := (&http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer res.Body.Close()
	var b bytes.Buffer
	_, _ = b.ReadFrom(res.Body)
	return res.StatusCode, b.String()
}

// TestRealTakeoverOfKamal turns a server that Kamal deployed testdata/kamal to into one of ours, and back. The workflow
// real.yml sets it up; like TestRealTakeover it belongs on a machine that nobody needs.
func TestRealTakeoverOfKamal(t *testing.T) {
	if os.Getenv("GOCKER_TAKEOVER_TEST") != "kamal" {
		t.Skip("set GOCKER_TAKEOVER_TEST to kamal and GOCKER_TAKEOVER_PROGRAM on a machine set up as in .github/workflows/real.yml")
	}
	oldPages = map[string]string{"shop.example.test": "the shop /", "www.shop.example.test": "the shop /", "staging.shop.example.test": "the rehearsal /"}
	log := os.Getenv("GOCKER_TAKEOVER_LOG")
	if log == "" {
		log = filepath.Join(t.TempDir(), "gocker.log")
	}
	o := &oldPanel{T: t, which: "kamal"}
	o.sitesAnswer("with Kamal", 30*time.Second)

	// Something to lose, and a certificate such as its web server gets for a real name.
	web := o.role("shop", "web", "")
	o.sh("docker", "exec", web, "sh", "-ec", "echo precious > storage/kept.txt && chown 1234:4321 storage/kept.txt && chmod 640 storage/kept.txt")
	o.sh("docker", "exec", "shop-db", "psql", "-U", "shop", "-d", "goods", "-c", "INSERT INTO goods VALUES ('two apples')")
	if got := o.sh("docker", "exec", "-e", "REDISCLI_AUTH="+oldPassword, "shop-redis", "redis-cli", "SET", "fruit", "a pear"); got != "OK" {
		t.Fatalf("Redis says %q", got)
	}
	o.sh("docker", "exec", "shop-pages", "sh", "-ec", "echo 'three pears' > /usr/share/nginx/html/index.html")
	key, chain := issue(t, "le.example.test")
	folder := kamalCerts + strings.Repeat("0a", 32)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(folder+"/le.example.test", append(key, chain...), 0o600); err != nil {
		t.Fatal(err)
	}
	o.sh("chown", "-R", "--reference="+filepath.Dir(filepath.Clean(kamalCerts)), kamalCerts) // as if the web server had written it
	mine, err := os.ReadFile("/tmp/cert.pem")
	if err != nil {
		t.Fatal(err)
	}
	certs := map[string][]byte{"safe.example.test": mine, "le.example.test": chain}

	// whole looks through the variables of the web app, so it finds the same databases that the app does.
	whole := func(when, web string) {
		t.Helper()
		if rows, fruit := o.goods(web); rows != "two apples" || fruit != "a pear" {
			t.Errorf("%s the databases hold %q and %q", when, rows, fruit)
		}
		if got := o.sh("docker", "exec", web, "sh", "-ec", "cat storage/kept.txt; stat -c '%u:%g %a' storage/kept.txt; wget -qO- http://shop-pages/"); got != "precious\n1234:4321 640\nthree pears" {
			t.Errorf("%s: %q", when, got)
		}
		if code, body := ask("shop.example.test", "/api/fruit"); code != 200 || body != "the api /fruit\n" {
			t.Errorf("%s the part of the name answers %d %q", when, code, body)
		}
	}
	whole("before", web)
	before := o.everything()
	t.Logf("before: %v", before)
	if len(before) != 13 { // 3 roles in 2 destinations, 3 small apps, 3 accessories, the web server
		t.Errorf("%d containers run", len(before))
	}
	folders := []string{"/root/shop-db/data", "/var/lib/docker/volumes/shop_storage/_data", "/var/lib/docker/volumes/shop_redis/_data", "/var/lib/docker/volumes/shop_pages/_data"}

	g := &newcomer{T: t, exe: os.Getenv("GOCKER_TAKEOVER_PROGRAM"), log: log, cfg: config.Config{DataDir: filepath.Join(t.TempDir(), "data"), PanelAddr: freeAddr(t), HTTPAddr: ":80", HTTPSAddr: ":443"}}
	g.start()
	t.Cleanup(func() { g.end(os.Interrupt) })
	g.signUp()
	o.sitesAnswer("with Gocker installed", 10*time.Second)
	var code struct{ Item struct{ ID string } }
	g.b.call("POST", "/repos", m{"cloneUrl": oldCode}, &code, 200)

	var found struct {
		Found []struct {
			Panel   string
			Problem *said
		}
	}
	g.b.call("GET", "/takeover", nil, &found, 200)
	if len(found.Found) != 1 || found.Found[0].Panel != "kamal" || found.Found[0].Problem != nil {
		t.Fatalf("found: %+v", found)
	}

	choose := func() (chosen []m) {
		t.Helper()
		var look struct {
			Items []struct {
				ID, Kind, Name, Project, Environment, From string
				Variables, Volumes                         int
				Size                                       int64
				Domains                                    []string
				Notes, Reaches                             []said
				Blocked                                    *said
				CodeAway                                   bool
			}
			Notes   []said
			Problem *said
		}
		g.b.call("POST", "/takeover/look", m{"panel": "kamal"}, &look, 200)
		t.Logf("about all: %+v", look.Notes)
		want := map[string]string{"shop-db": "database", "shop-redis": "database", "shop-pages": "app", "shop": "app shop.example.test www.shop.example.test", "shop-job": "app", "shop-cron": "app",
			"shop-staging": "app staging.shop.example.test", "shop-job-staging": "app", "shop-cron-staging": "app", "api": "app shop.example.test/api", "safe": "app safe.example.test", "le": "app le.example.test"}
		for _, i := range look.Items {
			t.Logf("%+v", i)
			if got := strings.Join(append([]string{i.Kind}, slices.Sorted(slices.Values(i.Domains))...), " "); got != want[i.Name] || i.Blocked != nil || len(i.Reaches) > 0 {
				t.Errorf("%s was read as %+v", i.Name, i)
			}
			delete(want, i.Name)
			repo := ""
			if i.Name == "api" {
				repo = code.Item.ID
			}
			chosen = append(chosen, m{"id": i.ID, "trust": false, "repoId": repo})
		}
		if len(want) > 0 || look.Problem != nil {
			t.Fatalf("not found: %v; %+v", want, look.Problem)
		}
		return chosen
	}

	arrived := func(st takingOver) map[string]string {
		t.Helper()
		t.Logf("%v\naway for %v", st, time.Duration(st.DownTo-st.DownFrom)*time.Millisecond)
		apps := map[string]string{}
		for _, i := range st.Items {
			apps[i.Name] = i.AppID
			if i.Status != "live" || i.Error != nil {
				t.Errorf("%s is not live", i.Name)
			}
			for _, d := range i.Domains {
				if d.OK == nil || !*d.OK {
					t.Errorf("%s was not reachable", d.Host)
				}
			}
		}
		for name := range before {
			if state := o.sh("docker", "inspect", "-f", "{{.State.Running}} {{.HostConfig.RestartPolicy.Name}}", name); state != "false no" {
				t.Errorf("%s of Kamal is not at rest: %s", name, state)
			}
		}
		o.sitesAnswer("here", 30*time.Second)
		whole("here", o.ours(apps["shop"], ""))
		if got := o.sh("docker", "exec", o.ours(apps["shop-staging"], ""), "cat", "storage/kept.txt"); got != "precious" {
			t.Errorf("the rehearsal has %q", got)
		}
		// The worker writes to its own copy, with its variables.
		beat := strings.SplitN(o.sh("docker", "exec", o.ours(apps["shop-job"], ""), "cat", "/app/storage/beat"), " ", 2)
		if at, err := strconv.ParseInt(beat[0], 10, 64); err != nil || time.Since(time.Unix(at, 0)) > 10*time.Second || beat[1] != "hello there" {
			t.Errorf("the worker wrote %q", beat)
		}
		for name, pemChain := range certs {
			conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", "127.0.0.1:443", &tls.Config{ServerName: name, InsecureSkipVerify: true}) // it is ours, and compared here
			if err != nil {
				t.Errorf("no secure connection to %s: %v", name, err)
				continue
			}
			first, _ := pem.Decode(pemChain)
			if got := conn.ConnectionState().PeerCertificates[0]; !bytes.Equal(got.Raw, first.Bytes) {
				t.Errorf("%s has another certificate than before, of %s", name, got.Issuer)
			}
			_ = conn.Close()
		}
		return apps
	}
	home := func() {
		t.Helper()
		if left := o.sh("docker", "ps", "-q", "--filter", "label=dev.gocker.app"); left != "" {
			t.Errorf("apps still run here: %s", left)
		}
		o.asBefore("after the way back", before)
		o.sitesAnswer("after the way back", 2*time.Minute)
		whole("after the way back", o.role("shop", "web", ""))
	}

	stop := watch(t)
	g.confirmed("/takeover/start", m{"panel": "kamal", "items": choose()}, nil)
	st := g.follow(20*time.Minute, "live")
	o.sitesAnswer("live", 30*time.Second)
	stop()
	apps := arrived(st)

	// Nothing here writes to the old data, and what runs at fixed times goes on doing so.
	prints := o.prints(folders)
	o.sh("docker", "exec", o.ours(apps["shop-db"], ""), "psql", "-U", "shop", "-d", "goods", "-c", "INSERT INTO goods VALUES ('one plum')", "-c", "CHECKPOINT")
	cron := o.ours(apps["shop-cron"], "")
	o.sh("docker", "exec", cron, "rm", "-f", "/app/storage/cron")
	eventually(t, "the next minute of the role with fixed times", 100*time.Second, func() bool {
		return o.sh("docker", "exec", cron, "sh", "-c", "cat /app/storage/cron 2> /dev/null || true") != ""
	})
	if now := o.prints(folders); !maps.Equal(now, prints) {
		t.Errorf("something here writes to the old data: %v, before %v", now, prints)
	}

	// The next versions: from a new image, and from a repository that was chosen at the start.
	const next = "127.0.0.1:5000/maker/shop:next"
	o.sh("docker", "tag", o.sh("docker", "inspect", "-f", "{{.Image}}", web), next)
	o.sh("docker", "push", "-q", next)
	g.b.call("PATCH", "/apps/"+apps["shop"], m{"image": next}, nil, 200)
	g.b.call("POST", "/apps/"+apps["shop"]+"/deploy", m{}, nil, 200)
	site{t, g.b, g.cfg, apps["shop"], ""}.waitLiveWithin(2, 5*time.Minute)
	g.b.call("PATCH", "/apps/"+apps["api"], m{"healthPath": ""}, nil, 200) // that code has no /up
	g.b.call("POST", "/apps/"+apps["api"]+"/deploy", m{}, nil, 200)
	site{t, g.b, g.cfg, apps["api"], ""}.waitLiveWithin(2, 10*time.Minute)
	o.sitesAnswer("with a new version", 30*time.Second)
	if code, body := ask("shop.example.test", "/api/"); code != 200 || !strings.Contains(body, "Hello World") {
		t.Errorf("the version from the repository answers %d %q", code, body)
	}

	g.confirmed("/takeover/back", m{}, nil)
	if st := g.follow(15*time.Minute, "returned"); st.Error != nil {
		t.Errorf("back with a problem: %v", st)
	}
	home()
	g.confirmed("/takeover/forget", m{}, nil)

	// The power goes out in the middle of the copies.
	g.confirmed("/takeover/start", m{"panel": "kamal", "items": choose()}, nil)
	for st = g.state(); !st.has("copying", "starting"); st = g.state() {
		if !slices.Contains([]string{"preparing", "switching"}, st.Phase) {
			t.Fatalf("too late to interrupt it: %v", st)
		}
	}
	t.Logf("interrupted: %v", st)
	g.end(os.Kill)
	time.Sleep(2 * time.Second)
	g.start()
	arrived(g.follow(20*time.Minute, "live"))

	var done takingOver
	g.b.call("POST", "/takeover/done", m{}, &done, 200)
	if done.Phase != "done" || len(done.Commands) != 2 || len(done.Keep) > 0 {
		t.Fatalf("done: %+v", done)
	}
	for _, c := range done.Commands {
		t.Logf("%s\n%s", c.Title.EN, c.Command)
		o.sh("sh", "-ec", c.Command)
	}
	o.sitesAnswer("after what was left is gone", 30*time.Second)
}

// issue makes a key and a certificate for a name, as they lie in a file of the old web server.
func issue(t *testing.T, name string) (key, chain []byte) {
	t.Helper()
	o := &oldPanel{T: t}
	o.makeCertificateFor(name)
	return o.cert["key"].([]byte), o.cert["certificate"].([]byte)
}
