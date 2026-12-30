package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func dockerRun(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// box is the only running container of an app.
func (s site) box() string {
	s.t.Helper()
	var ids []string
	eventually(s.t, "one container of "+s.slug, time.Minute, func() bool {
		ids = strings.Fields(dockerRun(s.t, "ps", "-q", "--filter", "label=dev.gocker.app="+s.id))
		return len(ids) == 1
	})
	return ids[0]
}

// TestRealEveryday does with real programs what people do every day and what the other tests only do with stand-ins:
// folders that stay, the search in the output, a warning about a word, the button of a README, a registry that calls
// the deploy address, and backups that go to another computer.
func TestRealEveryday(t *testing.T) {
	if os.Getenv("GOCKER_EVERYDAY_TEST") != "1" {
		t.Skip("needs GOCKER_EVERYDAY_TEST=1 and a container engine for itself")
	}
	cfg, b := startGocker(t)
	b.call("POST", "/auth/confirm", m{"password": e2ePassword}, nil, 200)
	create := func(t *testing.T, body m) site {
		t.Helper()
		b := &browser{t, b.base, b.c}
		var a appAnswer
		b.call("POST", "/apps", body, &a, 200)
		t.Cleanup(func() { b.call("DELETE", "/apps/"+a.Item.ID+"?data=1", nil, nil, 200) })
		return site{t, b, cfg, a.Item.ID, a.Item.Slug}
	}

	t.Run("a folder of an image stays from the first version on", func(t *testing.T) {
		s := create(t, m{"name": "Keeps", "source": "image", "image": "nginx:alpine", "port": 80, "web": true, "volumes": []m{{"name": "html", "path": "/usr/share/nginx/html"}, {"name": "data", "path": "/data"}}})
		s.waitLive(1)
		dockerRun(t, "exec", s.box(), "sh", "-c", "echo 'written in version 1' > /usr/share/nginx/html/index.html; echo kept > /data/note")
		s.b.call("POST", "/apps/"+s.id+"/deploy", m{}, nil, 200)
		s.waitLive(2)
		if code, body := s.visit(); code != 200 || !strings.Contains(body, "written in version 1") {
			t.Errorf("version 2 shows %d %q", code, body)
		}
		if got := dockerRun(t, "exec", s.box(), "cat", "/data/note"); got != "kept" {
			t.Errorf("the second folder has %q", got)
		}
	})

	t.Run("a word in the output is found, and reported once", func(t *testing.T) {
		type message struct {
			at   time.Time
			text string
		}
		var mu sync.Mutex
		var got []message
		l, err := net.Listen("tcp", dockerRun(t, "network", "inspect", "bridge", "-f", "{{(index .IPAM.Config 0).Gateway}}")+":0")
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			mu.Lock()
			got = append(got, message{time.Now(), string(raw)})
			mu.Unlock()
		})}
		go func() { _ = srv.Serve(l) }()
		defer srv.Close()
		texts := func() (out []string) {
			mu.Lock()
			defer mu.Unlock()
			for _, x := range got {
				out = append(out, x.text)
			}
			return out
		}

		quiet := create(t, m{"name": "Quiet", "source": "image", "image": "nginx:alpine", "port": 80, "web": true})
		s := create(t, m{"name": "Talks", "source": "image", "image": "alpine:3", "port": 0, "web": false,
			"runCmd": `n=0; while :; do n=$((n+1)); echo "line $n is fine"; [ -e /tmp/bad ] && echo "PANIC: tea is cold $n"; sleep 1; done`})
		s.waitLive(1)
		quiet.waitLive(1)
		s.b.call("POST", "/channels", m{"kind": "webhook", "name": "Test", "config": m{"url": "http://" + l.Addr().String() + "/", "inside": true}, "events": []string{"alert.firing", "alert.resolved"}, "enabled": true}, nil, 200)
		s.b.call("POST", "/alerts", m{"metric": "words", "word": "panic", "appId": s.id, "threshold": 3, "forSeconds": 60, "enabled": true}, nil, 200)

		time.Sleep(20 * time.Second)
		if x := texts(); len(x) != 0 {
			t.Fatalf("a message without a reason: %q", x)
		}
		box := s.box()
		dockerRun(t, "exec", box, "touch", "/tmp/bad")
		eventually(t, "the message about the word", 2*time.Minute, func() bool { return len(texts()) > 0 })
		time.Sleep(40 * time.Second)
		if x := texts(); len(x) != 1 || !strings.Contains(strings.ToLower(x[0]), "panic") {
			t.Errorf("one message was due, these came: %q", x)
		}
		dockerRun(t, "exec", box, "rm", "/tmp/bad")
		eventually(t, "the message that it is over", 4*time.Minute, func() bool { return len(texts()) == 2 })
		t.Logf("messages: %q", texts())

		var found struct {
			Items   []struct{ AppID, Line string }
			Missing []string
		}
		s.b.call("GET", "/logs/search?q=tea+is+cold", nil, &found, 200)
		if len(found.Items) == 0 || len(found.Missing) != 0 {
			t.Fatalf("the search found %d lines and missed %v", len(found.Items), found.Missing)
		}
		for _, x := range found.Items {
			if x.AppID != s.id || !strings.Contains(x.Line, "tea is cold") {
				t.Fatalf("the search found %+v", x)
			}
		}
	})

	t.Run("the button of a README", func(t *testing.T) {
		b := &browser{t, b.base, b.c}
		var repo struct {
			Item struct{ ID, DefaultBranch string }
		}
		b.callNet("POST", "/repos", m{"cloneUrl": "https://github.com/docker/welcome-to-docker"}, &repo, 200) // what the page sends after "Continue"
		var seen struct {
			Dockerfile bool
			Port       int
		}
		b.callNet("GET", "/repos/"+repo.Item.ID+"/inspect?branch="+repo.Item.DefaultBranch+"&dir=", nil, &seen, 200)
		if seen.Port == 0 {
			t.Fatalf("Gocker knows no port: %+v", seen)
		}
		s := create(t, m{"name": "Welcome", "source": "git", "repoId": repo.Item.ID, "branch": repo.Item.DefaultBranch, "buildMethod": "dockerfile", "dockerfile": "Dockerfile", "port": seen.Port, "web": true, "autoDeploy": false})
		s.waitLiveWithin(1, 8*time.Minute)
		if code, body := s.visit(); code != 200 || !strings.Contains(body, "<html") {
			t.Errorf("visitor sees %d %.200q", code, body)
		}
	})

	t.Run("a registry calls the deploy address", func(t *testing.T) {
		at := freeAddr(t)
		s := (*site)(nil)
		image := at + "/shop:latest"
		conf := filepath.Join(t.TempDir(), "config.yml")
		start := func(hook string) {
			text := "version: 0.1\nstorage: {filesystem: {rootdirectory: /var/lib/registry}}\nhttp: {addr: \"" + at + "\"}\n"
			if hook != "" { // as its own documentation shows it, so pulls are reported as well
				text += "notifications: {endpoints: [{name: gocker, url: \"" + hook + "\", timeout: 2s, threshold: 5, backoff: 1s}]}\n"
			}
			if err := os.WriteFile(conf, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			_ = exec.Command("docker", "rm", "-f", "e2e-registry").Run()
			dockerRun(t, "run", "-d", "--name", "e2e-registry", "--network", "host", "-v", "e2e-registry:/var/lib/registry", "-v", conf+":/etc/distribution/config.yml:ro", "registry:3")
			eventually(t, "the registry", time.Minute, func() bool {
				res, err := http.Get("http://" + at + "/v2/")
				if err != nil {
					return false
				}
				res.Body.Close()
				return res.StatusCode == 200
			})
		}
		defer func() {
			if t.Failed() {
				out, _ := exec.Command("docker", "logs", "--tail", "60", "e2e-registry").CombinedOutput()
				t.Logf("%s", out)
			}
			_ = exec.Command("docker", "rm", "-f", "e2e-registry").Run()
			_ = exec.Command("docker", "volume", "rm", "e2e-registry").Run()
		}()
		push := func(text string) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM nginx:alpine\nRUN echo '"+text+"' > /usr/share/nginx/html/index.html\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			dockerRun(t, "build", "-q", "-t", image, dir)
			dockerRun(t, "push", "-q", image)
		}
		start("")
		push("first shop")
		one := create(t, m{"name": "Shop", "source": "image", "image": image, "port": 80, "web": true})
		s = &one
		s.waitLive(1)
		var hook struct{ Path string }
		s.b.call("POST", "/apps/"+s.id+"/hook", m{}, &hook, 200)
		start("http://" + cfg.PanelAddr + hook.Path)
		push("second shop")
		eventually(t, "the new shop", 3*time.Minute, func() bool { _, body := s.visit(); return strings.Contains(body, "second shop") })
		// Our own pull is reported to us as well. It must not start the next version, and that one the next.
		time.Sleep(45 * time.Second)
		var log struct {
			Items []struct {
				Number          int
				Trigger, Status string
			}
		}
		s.b.call("GET", "/apps/"+s.id+"/deployments", nil, &log, 200)
		t.Logf("versions: %+v", log.Items)
		if n := len(log.Items); n != 2 {
			t.Errorf("one push made %d versions", n-1)
		}
	})

	t.Run("backups go to another computer over SFTP", func(t *testing.T) {
		s := create(t, m{"name": "Diary", "source": "image", "image": "nginx:alpine", "port": 80, "web": true, "volumes": []m{{"name": "html", "path": "/usr/share/nginx/html"}}})
		s.waitLive(1)
		write := func(text string) {
			dockerRun(t, "exec", s.box(), "sh", "-c", "echo '"+text+"' > /usr/share/nginx/html/index.html")
		}
		write("dear diary")

		dockerRun(t, "run", "-d", "--name", "e2e-nas", "alpine:3", "sh", "-c", `apk add -q --no-cache openssh-server openssh-sftp-server && ssh-keygen -A && adduser -D keeper && echo "keeper:only-for-this-test" | chpasswd && exec /usr/sbin/sshd -D -e -o PasswordAuthentication=yes`)
		defer func() {
			if t.Failed() {
				out, _ := exec.Command("docker", "logs", "--tail", "60", "e2e-nas").CombinedOutput()
				t.Logf("%s", out)
			}
			_ = exec.Command("docker", "rm", "-f", "e2e-nas").Run()
		}()
		nas := "sftp://" + dockerRun(t, "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", "e2e-nas")
		eventually(t, "the other computer", time.Minute, func() bool {
			c, err := net.DialTimeout("tcp", strings.TrimPrefix(nas, "sftp://")+":22", time.Second)
			if err != nil {
				return false
			}
			c.Close()
			return true
		})
		var seen struct{ HostKey string }
		s.b.call("POST", "/backups/remote/look", m{"endpoint": nas}, &seen, 200)
		s.b.call("PUT", "/backups/remote", m{"endpoint": nas, "hostKey": seen.HostKey, "folder": "gocker/home", "accessKey": "keeper", "secret": "only-for-this-test", "passphrase": "a long passphrase for the test", "apps": true, "keep": 3, "try": true}, nil, 200)
		s.b.call("POST", "/backups", m{"kind": "app", "appId": s.id}, nil, 200)
		type copied struct {
			Copies []struct{ ID, Kind, Status, Error string }
		}
		var there copied
		eventually(t, "the copy on the other computer", 3*time.Minute, func() bool {
			s.b.call("GET", "/backups/remote", nil, &there, 200)
			for _, c := range there.Copies {
				if c.Status == "failed" || c.Error != "" {
					t.Fatalf("the copy failed: %+v", c)
				}
			}
			return len(there.Copies) > 0 && there.Copies[0].Status == "done"
		})
		files := dockerRun(t, "exec", "e2e-nas", "find", "/home/keeper/gocker", "-type", "f")
		t.Logf("on the other computer: %s", files)
		if files == "" || dockerRun(t, "exec", "e2e-nas", "sh", "-c", "grep -rl 'dear diary' /home/keeper/gocker || true") != "" {
			t.Error("the copy is missing or not encrypted")
		}

		// The file here is lost, the one over there brings the diary back.
		var local struct{ Items []struct{ ID, AppID string } }
		s.b.call("GET", "/backups", nil, &local, 200)
		for _, x := range local.Items {
			s.b.call("DELETE", "/backups/"+x.ID, nil, nil, 200)
		}
		write("spoiled")
		s.b.call("POST", "/backups/remote/copies/"+there.Copies[0].ID+"/fetch", m{}, nil, 200)
		eventually(t, "the copy to be back", 2*time.Minute, func() bool {
			var now struct{ Items []struct{ ID, Status string } }
			s.b.call("GET", "/backups", nil, &now, 200)
			for _, x := range now.Items {
				if x.Status == "done" || x.Status == "ok" || x.Status == "ready" {
					s.b.call("POST", "/backups/"+x.ID+"/restore", m{}, nil, 200)
					return true
				}
			}
			t.Logf("backups: %+v", now.Items)
			return false
		})
		eventually(t, "the diary as it was", 2*time.Minute, func() bool { _, body := s.visit(); return strings.Contains(body, "dear diary") })
	})
}

// TestRealStorages sends a backup to real programs that offer files: Nextcloud, the web server Apache, and the FTP
// servers vsftpd, which insists on one TLS session for everything, and ProFTPD, which many storage boxes run.
func TestRealStorages(t *testing.T) {
	if os.Getenv("GOCKER_EVERYDAY_TEST") == "" {
		t.Skip("needs GOCKER_EVERYDAY_TEST and a container engine")
	}
	cfg, b := startGocker(t)
	b.call("POST", "/auth/confirm", m{"password": e2ePassword}, nil, 200)
	var a appAnswer
	b.call("POST", "/apps", m{"name": "Diary", "source": "image", "image": "nginx:alpine", "port": 80, "web": true, "volumes": []m{{"name": "html", "path": "/usr/share/nginx/html"}}}, &a, 200)
	s := site{t, b, cfg, a.Item.ID, a.Item.Slug}
	s.waitLive(1)
	write := func(text string) {
		dockerRun(t, "exec", s.box(), "sh", "-c", "echo '"+text+"' > /usr/share/nginx/html/index.html")
	}

	const cert = `apk add -q --no-cache openssl && openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=nas -keyout /key.pem -out /cert.pem 2>/dev/null && `
	const debianCert = `apt-get update -qq && apt-get install -y -qq openssl proftpd-core proftpd-mod-crypto >/dev/null && openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=nas -keyout /key.pem -out /cert.pem 2>/dev/null && chmod 600 /key.pem && `
	address := func(name string) string {
		return dockerRun(t, "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", name)
	}
	for _, c := range []struct {
		name, port, files string
		start             func() (endpoint string)
	}{
		{"nextcloud", "443", "/var/www/html/data/ada/files", func() string {
			dockerRun(t, "run", "-d", "--name", "e2e-store", "-e", "SQLITE_DATABASE=nc", "-e", "NEXTCLOUD_ADMIN_USER=ada", "-e", "NEXTCLOUD_ADMIN_PASSWORD=only-for-this-test", "-e", "NEXTCLOUD_TRUSTED_DOMAINS=*", "nextcloud:stable-apache")
			dockerRun(t, "run", "-d", "--name", "e2e-front", "nginx:alpine", "sh", "-c", cert+`echo 'server { listen 443 ssl; ssl_certificate /cert.pem; ssl_certificate_key /key.pem; client_max_body_size 0; location / { proxy_pass http://`+address("e2e-store")+`; proxy_set_header Host $host; } }' > /etc/nginx/conf.d/default.conf && exec nginx -g 'daemon off;'`)
			eventually(t, "Nextcloud to be set up", 5*time.Minute, func() bool {
				out, _ := exec.Command("docker", "exec", "-u", "www-data", "e2e-store", "php", "occ", "status").CombinedOutput()
				if !strings.Contains(string(out), "installed: true") {
					return false
				}
				out, _ = exec.Command("docker", "exec", "e2e-front", "wget", "-qO-", "http://"+address("e2e-store")+"/status.php").CombinedOutput()
				return strings.Contains(string(out), `"installed":true`)
			})
			return "davs://" + address("e2e-front") + "/remote.php/dav/files/ada"
		}},
		{"apache", "443", "/files", func() string {
			dockerRun(t, "run", "-d", "--name", "e2e-store", "httpd:2.4", "sh", "-c", `apt-get update -qq && apt-get install -y -qq openssl >/dev/null && `+strings.TrimPrefix(cert, "apk add -q --no-cache openssl && ")+`mkdir /files /locks && chown www-data /files /locks && htpasswd -bc /users ada only-for-this-test && cat >> conf/httpd.conf <<'E'
LoadModule ssl_module modules/mod_ssl.so
LoadModule dav_module modules/mod_dav.so
LoadModule dav_fs_module modules/mod_dav_fs.so
Listen 443
DavLockDBType sdbm
DavLockDB /locks/db
Alias /dav /files
<VirtualHost *:443>
SSLEngine on
SSLCertificateFile /cert.pem
SSLCertificateKeyFile /key.pem
<Directory /files>
Dav On
AuthType Basic
AuthName files
AuthUserFile /users
Require valid-user
</Directory>
</VirtualHost>
E
exec httpd-foreground`)
			return "davs://" + address("e2e-store") + "/dav"
		}},
		{"vsftpd", "21", "/home/ada", func() string {
			dockerRun(t, "run", "-d", "--init", "--name", "e2e-store", "alpine:3", "sh", "-c", cert+`apk add -q --no-cache vsftpd && adduser -D ada && echo "ada:only-for-this-test" | chpasswd && printf '%s\n' listen=YES background=NO anonymous_enable=NO local_enable=YES write_enable=YES seccomp_sandbox=NO ssl_enable=YES force_local_data_ssl=YES force_local_logins_ssl=YES require_ssl_reuse=YES rsa_cert_file=/cert.pem rsa_private_key_file=/key.pem xferlog_enable=YES xferlog_std_format=NO log_ftp_protocol=YES debug_ssl=YES vsftpd_log_file=/ftp.log > /ftp.conf && exec vsftpd /ftp.conf`)
			return "ftps://" + address("e2e-store")
		}},
		{"proftpd", "21", "/home/ada", func() string {
			dockerRun(t, "run", "-d", "--name", "e2e-store", "debian:stable-slim", "sh", "-c", debianCert+`useradd -m -s /bin/sh ada && echo "ada:only-for-this-test" | chpasswd && printf '%s\n' 'LoadModule mod_tls.c' 'DefaultRoot ~' 'TLSEngine on' 'TLSRequired on' 'TLSRSACertificateFile /cert.pem' 'TLSRSACertificateKeyFile /key.pem' 'TLSLog /ftp.log' > /etc/proftpd/conf.d/tls.conf && proftpd -l && exec proftpd -n`)
			return "ftps://" + address("e2e-store")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, b := s, *b
			b.t = t
			s.t, s.b = t, &b
			defer func() {
				for _, name := range []string{"e2e-store", "e2e-front"} {
					if out, err := exec.Command("docker", "logs", "--tail", "40", name).CombinedOutput(); err == nil && t.Failed() {
						t.Logf("%s: %s", name, out)
						out, _ = exec.Command("docker", "exec", name, "tail", "-n", "60", "/ftp.log").CombinedOutput()
						t.Logf("its own words: %s", out)
					}
					_ = exec.Command("docker", "rm", "-f", "-v", name).Run()
				}
			}()
			endpoint := c.start()
			host, _, _ := strings.Cut(endpoint[strings.Index(endpoint, "://")+3:], "/")
			eventually(t, "the storage", 3*time.Minute, func() bool {
				conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, c.port), time.Second)
				if err != nil {
					return false
				}
				conn.Close()
				return true
			})
			write("dear diary, today " + c.name)
			var seen struct{ HostKey string }
			b.call("POST", "/backups/remote/look", m{"endpoint": endpoint}, &seen, 200)
			if !strings.HasPrefix(seen.HostKey, "SHA256:") {
				t.Fatalf("no fingerprint: %+v", seen)
			}
			way := m{"endpoint": endpoint, "hostKey": seen.HostKey, "folder": "gocker/home", "accessKey": "ada", "secret": "only-for-this-test", "passphrase": "a long passphrase for the test", "apps": true, "keep": 3}
			for range 2 { // the folder is there the second time
				b.call("PUT", "/backups/remote", way, nil, 200)
			}
			b.call("POST", "/backups", m{"kind": "app", "appId": s.id}, nil, 200)
			type copied struct {
				Copies []struct{ ID, Kind, Status, Error string }
			}
			var there copied
			arrived := func() bool {
				b.call("GET", "/backups/remote", nil, &there, 200)
				for _, x := range there.Copies {
					if x.Error != "" {
						t.Fatalf("the copy failed: %+v", x)
					}
				}
				return len(there.Copies) == 1 && there.Copies[0].Status == "done"
			}
			eventually(t, "the copy", 3*time.Minute, arrived)
			files := dockerRun(t, "exec", "e2e-store", "sh", "-c", "cd "+c.files+" && find gocker -type f")
			t.Logf("there: %s", files)
			if !strings.HasSuffix(files, ".tar.gz.enc") || strings.Contains(files, "\n") {
				t.Error("that is not one whole copy")
			}

			// Everything here forgets it. Then it is found again and brings the diary back.
			var local struct{ Items []struct{ ID, Status string } }
			b.call("GET", "/backups", nil, &local, 200)
			for _, x := range local.Items {
				b.call("DELETE", "/backups/"+x.ID, nil, nil, 200)
			}
			b.call("DELETE", "/backups/remote", nil, nil, 200)
			b.call("PUT", "/backups/remote", way, nil, 200)
			b.call("POST", "/backups/remote/scan", m{}, nil, 200)
			if !arrived() {
				t.Fatalf("not found again: %+v", there)
			}
			write("spoiled")
			id := there.Copies[0].ID
			b.call("POST", "/backups/remote/copies/"+id+"/fetch", m{}, nil, 200)
			eventually(t, "the copy to be back", 2*time.Minute, func() bool {
				b.call("GET", "/backups", nil, &local, 200)
				return len(local.Items) == 1 && local.Items[0].Status != "running"
			})
			b.call("POST", "/backups/"+id+"/restore", m{}, nil, 200)
			eventually(t, "the diary as it was", 2*time.Minute, func() bool { _, body := s.visit(); return strings.Contains(body, "today "+c.name) })
			b.call("DELETE", "/backups/remote/copies/"+id, nil, nil, 200)
			if left := dockerRun(t, "exec", "e2e-store", "sh", "-c", "cd "+c.files+" && find gocker -type f"); left != "" {
				t.Errorf("still there: %s", left)
			}
			b.call("DELETE", "/backups/remote", nil, nil, 200)
			b.call("GET", "/backups", nil, &local, 200)
			for _, x := range local.Items {
				b.call("DELETE", "/backups/"+x.ID, nil, nil, 200)
			}
		})
	}
}

// TestRealLaravel puts a Laravel project with Horizon, Reverb and a clock online, the way people have asked for: one app
// and three processes from the same code. GOCKER_LARAVEL_TEST is the folder of the project.
func TestRealLaravel(t *testing.T) {
	dir := os.Getenv("GOCKER_LARAVEL_TEST")
	if dir == "" {
		t.Skip("needs GOCKER_LARAVEL_TEST, the folder of a Laravel project, and a container engine")
	}
	cfg, b := startGocker(t)
	b.call("POST", "/auth/confirm", m{"password": e2ePassword}, nil, 200)

	var redis appAnswer
	b.call("POST", "/apps", m{"name": "Queue store", "source": "image", "image": "valkey/valkey:8-alpine", "port": 6379, "web": false}, &redis, 200)
	store := site{t, b, cfg, redis.Item.ID, redis.Item.Slug}
	store.waitLive(1)

	var pack bytes.Buffer
	z := zip.NewWriter(&pack)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			if name == "vendor" || name == "node_modules" || name == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		w, err := z.Create(filepath.ToSlash(name))
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		_, err = w.Write(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("POST", b.base+"/uploads?name=laravel.zip", &pack)
	req.Header.Set("X-Gocker", "1")
	res, err := b.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Item  struct{ ID string }
		Found json.RawMessage
	}
	b.read("POST", "/uploads", res, &sent, 200)
	t.Logf("found: %s", sent.Found)

	env := []m{}
	for k, v := range map[string]string{"APP_KEY": os.Getenv("GOCKER_LARAVEL_KEY"), "APP_ENV": "production", "LOG_CHANNEL": "stderr", "QUEUE_CONNECTION": "redis", "CACHE_STORE": "redis", "SESSION_DRIVER": "redis",
		"REDIS_CLIENT": "predis", "REDIS_HOST": store.slug, "BROADCAST_CONNECTION": "log", "REVERB_APP_ID": "1", "REVERB_APP_KEY": "test-key", "REVERB_APP_SECRET": "test-secret"} {
		env = append(env, m{"key": k, "value": v, "secret": k == "APP_KEY"})
	}
	var a appAnswer
	b.call("POST", "/apps", m{"name": "Laravel", "source": "upload", "uploadId": sent.Item.ID, "buildMethod": "auto", "port": 3000, "web": true, "env": env}, &a, 200)
	web := site{t, b, cfg, a.Item.ID, a.Item.Slug}
	web.waitLiveWithin(1, 15*time.Minute)
	if code, body := web.visitAt("/result", ""); code != 200 || !strings.Contains(body, "nothing yet") {
		t.Fatalf("the page says %d %.300q", code, body)
	}

	add := func(name, cmd string) site {
		var p appAnswer
		b.call("POST", "/apps/"+web.id+"/processes", m{"name": name, "runCmd": cmd}, &p, 200)
		s := site{t, b, cfg, p.Item.ID, p.Item.Slug}
		s.waitLiveWithin(1, 5*time.Minute)
		return s
	}
	horizon := add("horizon", "php artisan horizon")
	add("clock", "php artisan schedule:work")
	defer func() {
		if t.Failed() { // what Horizon itself says is the first thing one wants to know
			for _, c := range [][]string{{"logs", "--tail", "60", horizon.box()}, {"top", horizon.box()}, {"exec", horizon.box(), "php", "artisan", "horizon:status"},
				{"exec", horizon.box(), "php", "artisan", "queue:failed"}, {"exec", horizon.box(), "php", "artisan", "horizon:supervisors"}, {"logs", "--tail", "40", web.box()}} {
				out, err := exec.Command("docker", c...).CombinedOutput()
				t.Logf("docker %s: %v\n%s", strings.Join(c, " "), err, out)
			}
		}
	}()
	reverb := add("reverb", "php artisan reverb:start --host=0.0.0.0 --port=8080")

	if code, body := web.visitAt("/order", ""); code != 200 {
		t.Fatalf("the order: %d %.300q", code, body)
	}
	eventually(t, "Horizon to do the job", time.Minute, func() bool { _, body := web.visitAt("/result", ""); return strings.Contains(body, "coffee is ready") })
	eventually(t, "the clock to have run", 2*time.Minute, func() bool { _, body := web.visitAt("/clock", ""); return strings.Contains(body, "ticked") })
	if out := dockerRun(t, "exec", web.box(), "php", "-r", fmt.Sprintf(`$f=fsockopen("%s",8080,$n,$e,5); fwrite($f,"GET /app/test-key HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n"); echo fgets($f);`, reverb.slug)); !strings.Contains(out, "101") {
		t.Errorf("Reverb answers %q", out)
	}
	if out := dockerRun(t, "exec", horizon.box(), "php", "artisan", "horizon:status"); !strings.Contains(out, "running") {
		t.Errorf("Horizon says %q", out)
	}

	// A new version replaces all of them together.
	b.call("POST", "/apps/"+web.id+"/deploy", m{}, nil, 200)
	web.waitLiveWithin(2, 10*time.Minute)
	if code, _ := web.visitAt("/result", ""); code != 200 {
		t.Errorf("version 2 answers %d", code)
	}
}
