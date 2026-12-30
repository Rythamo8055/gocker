package backup

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/s3"
)

// ownCert is a certificate that a computer has made itself.
func ownCert(t *testing.T) tls.Certificate {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	who := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "nas"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	raw, err := x509.CreateCertificate(rand.Reader, who, who, public, private)
	must(t, err)
	leaf, err := x509.ParseCertificate(raw)
	must(t, err)
	return tls.Certificate{Certificate: [][]byte{raw}, PrivateKey: private, Leaf: leaf}
}

// cloud is a small WebDAV server. Its files lie below /dav/ada.
type cloud struct {
	*httptest.Server
	dir   string
	print string
	asked atomic.Int32
	most  int64 // it cuts files off here, 0 = it does not
}

func startCloud(t *testing.T) *cloud {
	t.Helper()
	c := &cloud{dir: t.TempDir()}
	c.Server = httptest.NewUnstartedServer(c)
	cert := ownCert(t)
	c.TLS, c.print = &tls.Config{Certificates: []tls.Certificate{cert}}, printOf(cert.Leaf)
	c.StartTLS()
	t.Cleanup(c.Close)
	return c
}

func (c *cloud) address() string { return "davs://" + c.Listener.Addr().String() + "/dav/ada" }

func (c *cloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, pass, ok := r.BasicAuth()
	if ok {
		c.asked.Add(1)
	}
	if user != "ada" || pass != "secret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	at := func(p string) string {
		rest, ok := strings.CutPrefix(p, "/dav/ada")
		if !ok {
			return filepath.Join(c.dir, "\x00")
		}
		return filepath.Join(c.dir, filepath.FromSlash(path.Clean("/"+rest)))
	}
	file := at(r.URL.Path)
	says := func(err error, good int) {
		switch {
		case errors.Is(err, os.ErrNotExist):
			w.WriteHeader(http.StatusNotFound)
		case err != nil:
			w.WriteHeader(http.StatusConflict)
		default:
			w.WriteHeader(good)
		}
	}
	switch r.Method {
	case "MKCOL":
		if exists(file) {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		says(os.Mkdir(file, 0o700), http.StatusCreated)
	case http.MethodPut:
		b, _ := io.ReadAll(r.Body)
		if c.most > 0 {
			b = b[:min(int64(len(b)), c.most)]
		}
		says(os.WriteFile(file, b, 0o600), http.StatusCreated)
	case http.MethodGet:
		http.ServeFile(w, r, file)
	case http.MethodDelete:
		_, err := os.Stat(file)
		says(errors.Join(err, os.RemoveAll(file)), http.StatusNoContent)
	case "MOVE":
		to, _ := http.NewRequest("GET", r.Header.Get("Destination"), nil)
		if r.Header.Get("Overwrite") != "T" {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		says(os.Rename(file, at(to.URL.Path)), http.StatusCreated)
	case "PROPFIND":
		info, err := os.Stat(file)
		if err != nil {
			says(err, 0)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		fmt.Fprint(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns">`)
		one := func(href string, i os.FileInfo) {
			kind, size := "<d:collection/>", ""
			if !i.IsDir() {
				kind, size = "", fmt.Sprintf("<d:getcontentlength>%d</d:getcontentlength>", i.Size())
			}
			fmt.Fprintf(w, `<d:response><d:href>%s</d:href><d:propstat><d:prop>%s<d:getlastmodified>%s</d:getlastmodified><d:resourcetype>%s</d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat><d:propstat><d:prop><oc:size/></d:prop><d:status>HTTP/1.1 404 Not Found</d:status></d:propstat></d:response>`,
				href, size, i.ModTime().UTC().Format(http.TimeFormat), kind)
		}
		one(r.URL.EscapedPath(), info)
		if info.IsDir() && r.Header.Get("Depth") == "1" {
			all, _ := os.ReadDir(file)
			for _, e := range all {
				i, _ := e.Info()
				one(strings.TrimSuffix(r.URL.EscapedPath(), "/")+"/"+e.Name(), i)
			}
		}
		fmt.Fprint(w, `</d:multistatus>`)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// oldNAS is a small server for FTP with TLS. It insists that connections for files belong to the one that signed in.
type oldNAS struct {
	addr, dir, print string
	asked            atomic.Int32
	plain            bool // it knows nothing of TLS
	simple           bool // it knows neither EPSV nor MLSD, and does not replace files
	most             int64
	conf             *tls.Config
}

func startOldNAS(t *testing.T, n *oldNAS) *oldNAS {
	t.Helper()
	cert := ownCert(t)
	n.dir, n.print, n.conf = t.TempDir(), printOf(cert.Leaf), &tls.Config{Certificates: []tls.Certificate{cert}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { _ = l.Close() })
	n.addr = l.Addr().String()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go n.serve(c)
		}
	}()
	return n
}

func (n *oldNAS) serve(conn net.Conn) {
	defer func() { conn.Close() }()
	in := bufio.NewReader(conn)
	say := func(s string) { fmt.Fprintf(conn, "%s\r\n", s) }
	say("220-Welcome\r\n220 to the old one")
	var wait net.Listener
	var from string
	user, in2, dir := "", false, "/"
	at := func(p string) string {
		if !strings.HasPrefix(p, "/") {
			p = path.Join(dir, p)
		}
		return filepath.Join(n.dir, filepath.FromSlash(path.Clean(p)))
	}
	data := func(use func(io.ReadWriter)) {
		if wait == nil {
			say("425 no")
			return
		}
		say("150 here it comes")
		raw, err := wait.Accept()
		_ = wait.Close()
		if wait = nil; err != nil {
			return
		}
		c := tls.Server(raw, n.conf)
		if c.Handshake() != nil {
			_ = raw.Close()
			say("425 no TLS")
			return
		}
		if !c.ConnectionState().DidResume {
			_ = raw.Close()
			say("522 the session of this connection has to be used")
			return
		}
		use(c)
		_ = c.Close()
		say("226 done")
	}
	listen := func() int {
		wait, _ = net.Listen("tcp", "127.0.0.1:0")
		return wait.Addr().(*net.TCPAddr).Port
	}
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		cmd, arg, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
		if !in2 && !strings.Contains("AUTH USER PASS QUIT", cmd) {
			say("530 sign in first")
			continue
		}
		switch cmd {
		case "AUTH":
			if n.plain {
				say("502 what?")
				continue
			}
			say("234 go on")
			c := tls.Server(conn, n.conf)
			if c.Handshake() != nil {
				return
			}
			conn, in = c, bufio.NewReader(c)
		case "USER":
			user = arg
			say("331 and the password?")
		case "PASS":
			n.asked.Add(1)
			if in2 = user == "ada" && arg == "secret"; !in2 {
				say("530 no")
				continue
			}
			say("230 hello")
		case "PBSZ", "PROT", "TYPE":
			say("200 fine")
		case "MKD":
			if os.Mkdir(at(arg), 0o700) != nil {
				say("550 no")
				continue
			}
			say(`257 "` + arg + `"`)
		case "CWD":
			if i, err := os.Stat(at(arg)); err != nil || !i.IsDir() {
				say("550 no such folder")
				continue
			}
			dir = path.Join("/", dir, arg)
			say("250 there")
		case "EPSV":
			if n.simple {
				say("500 what?")
				continue
			}
			say(fmt.Sprintf("229 Entering Extended Passive Mode (|||%d|)", listen()))
		case "PASV":
			p := listen()
			say(fmt.Sprintf("227 Entering Passive Mode (10,9,8,7,%d,%d).", p>>8, p&255)) // an address nobody reaches
		case "STOR":
			data(func(c io.ReadWriter) {
				b, _ := io.ReadAll(c)
				if n.most > 0 {
					b = b[:min(int64(len(b)), n.most)]
				}
				_ = os.WriteFile(at(arg), b, 0o600)
			})
		case "RETR":
			b, err := os.ReadFile(at(arg))
			if err != nil {
				say("550 no such file")
				continue
			}
			data(func(c io.ReadWriter) { _, _ = c.Write(b) })
		case "SIZE":
			i, err := os.Stat(at(arg))
			if err != nil || i.IsDir() {
				say("550 no such file")
				continue
			}
			say(fmt.Sprintf("213 %d", i.Size()))
		case "MDTM":
			say("213 20261230101112.500")
		case "DELE":
			if os.Remove(at(arg)) != nil {
				say("550 no")
				continue
			}
			say("250 gone")
		case "RNFR":
			from = at(arg)
			say("350 to what?")
		case "RNTO":
			if n.simple && exists(at(arg)) || os.Rename(from, at(arg)) != nil {
				say("553 no")
				continue
			}
			say("250 renamed")
		case "MLSD", "NLST":
			if cmd == "MLSD" && n.simple {
				say("502 what?")
				continue
			}
			all, _ := os.ReadDir(at(dir))
			data(func(c io.ReadWriter) {
				for _, e := range all {
					i, _ := e.Info()
					kind := "file"
					if e.IsDir() {
						kind = "dir"
					}
					if cmd == "NLST" {
						fmt.Fprintf(c, "%s\r\n", e.Name())
						continue
					}
					fmt.Fprintf(c, "Type=%s;Size=%d;Modify=20261230101112; %s\r\n", kind, i.Size(), e.Name())
				}
			})
		case "QUIT":
			say("221 bye")
			return
		default:
			say("502 what?")
		}
	}
}

// TestFarFolders asks the same of every storage where one signs in: files arrive whole, take the place of older ones,
// are listed, come back and go away.
func TestFarFolders(t *testing.T) {
	c, n, old := startCloud(t), startOldNAS(t, &oldNAS{}), startOldNAS(t, &oldNAS{simple: true})
	open := func(endpoint, user, pass, print string) depot {
		u, err := boxURL(endpoint)
		must(t, err)
		if u.Scheme == "davs" {
			return newDAV(u, user, pass, print)
		}
		return &ftps{hostPort(u, "21"), u.Hostname(), user, pass, print}
	}
	for name, at := range map[string]struct {
		endpoint, print, dir string
		asked                *atomic.Int32
		cut                  *int64
	}{
		"WebDAV":        {c.address(), c.print, c.dir, &c.asked, &c.most},
		"FTPS":          {"ftps://" + n.addr, n.print, n.dir, &n.asked, &n.most},
		"FTPS, simpler": {"ftps://" + old.addr, old.print, old.dir, &old.asked, &old.most},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, b := t.Context(), open(at.endpoint, "ada", "secret", at.print)
			data := make([]byte, 300_000)
			_, _ = rand.Read(data)
			part := func(off, n int64) io.Reader { return bytes.NewReader(data[off : off+n]) }
			for range 2 { // the second one takes the place of the first
				must(t, b.Put(ctx, "a/b/file.enc", int64(len(data)), part))
			}
			must(t, b.Put(ctx, "top.enc", 3, part))
			if size, err := b.Size(ctx, "a/b/file.enc"); err != nil || size != int64(len(data)) {
				t.Errorf("%d, %v", size, err)
			}
			r, size, err := b.Get(ctx, "a/b/file.enc")
			must(t, err)
			got, err := io.ReadAll(r)
			if err = errors.Join(err, r.Close()); err != nil || !bytes.Equal(got, data) || size != int64(len(data)) {
				t.Errorf("%d of %d bytes came back, %v", len(got), size, err)
			}
			for prefix, want := range map[string]string{"a/b/": "a/b/file.enc", "": "top.enc", "nowhere/": ""} {
				all, err := b.List(ctx, prefix, 10)
				if err != nil || (len(all) == 1) != (want != "") || want != "" && (all[0].Key != want || all[0].Size == 0 || all[0].Modified.IsZero()) {
					t.Errorf("%q: %+v, %v", prefix, all, err)
				}
			}
			if left, _ := os.ReadDir(filepath.Join(at.dir, "a", "b")); len(left) != 1 {
				t.Errorf("%v", left)
			}

			// A storage that is full without saying so must not leave a copy that looks whole.
			*at.cut = 1000
			if err := b.Put(ctx, "a/cut.enc", int64(len(data)), part); !hasCode(err, errCutShort.Code) || exists(filepath.Join(at.dir, "a", "cut.enc")) {
				t.Errorf("half a copy: %v", err)
			}
			*at.cut = 0
			b.Tidy(ctx, "a/cut.enc")
			if left, _ := filepath.Glob(filepath.Join(at.dir, "a", "cut*")); len(left) > 0 {
				t.Errorf("half a copy stays: %v", left)
			}

			for range 2 {
				must(t, b.Delete(ctx, "a/b/file.enc"))
			}
			if _, _, err := b.Get(ctx, "a/b/file.enc"); s3.Code(err) != "NoSuchKey" {
				t.Errorf("a deleted file: %v", err)
			}
			if _, err := open(at.endpoint, "ada", "other", at.print).Size(ctx, "top.enc"); !hasCode(err, errBoxLogin.Code) {
				t.Errorf("a wrong password: %v", err)
			}
			// Whoever is in between hears no password: neither with another fingerprint, nor without a known authority.
			before := at.asked.Load()
			if _, err := open(at.endpoint, "ada", "secret", "SHA256:other").Size(ctx, "top.enc"); !hasCode(err, errOtherKey.Code) {
				t.Errorf("another certificate: %v", err)
			}
			if _, err := open(at.endpoint, "ada", "secret", "").Size(ctx, "top.enc"); err == nil {
				t.Error("a certificate that nobody vouches for is taken")
			}
			if at.asked.Load() != before {
				t.Error("the password was sent")
			}
			u, _ := boxURL(at.endpoint)
			if print, err := lookAtCert(ctx, u); err != nil || print != at.print || at.asked.Load() != before {
				t.Errorf("it shows %q, %v", print, err)
			}
		})
	}
}

func TestFTPWithoutTLS(t *testing.T) {
	n := startOldNAS(t, &oldNAS{plain: true})
	b := &ftps{n.addr, "127.0.0.1", "ada", "secret", ""}
	if _, err := b.Size(t.Context(), "x"); !hasCode(err, errNoTLS.Code) || n.asked.Load() != 0 {
		t.Errorf("%v, the password was sent %d times", err, n.asked.Load())
	}
}

func TestCopiesOverWebDAV(t *testing.T) {
	c, w := startCloud(t), newWorld(t)
	w.app("app_a", core.StateRunning, map[string]map[string]string{"data": {"a.txt": "very secret words"}})
	var seen struct{ HostKey string }
	w.ok("POST", "/backups/remote/look", `{"endpoint":"`+c.address()+`/"}`, &seen)
	if seen.HostKey != c.print || c.asked.Load() != 0 {
		t.Fatalf("it shows %q", seen.HostKey)
	}
	settings := func(more string) string {
		return `{"endpoint":"` + c.address() + `","folder":"gocker/one","accessKey":"ada","apps":true,"keep":2,"hostKey":"` + c.print + `","passphrase":"` + storagePass + `"` + more + `}`
	}
	if status, code, _, _ := w.call("owner", "PUT", "/backups/remote", settings(`,"secret":"wrong"`), true); status < 400 || code != "storage_keys" {
		t.Errorf("%d %s", status, code)
	}
	w.ok("PUT", "/backups/remote", settings(`,"secret":"secret"`), nil)
	w.s.launch(w.s.send)
	w.make(`{"kind":"app","appId":"app_a"}`)
	w.copies(allSent(1))
	names, err := os.ReadDir(filepath.Join(c.dir, "gocker", "one"))
	if err != nil || len(names) != 1 || !strings.HasSuffix(names[0].Name(), ".tar.gz.enc") {
		t.Fatalf("%v, %v", names, err)
	}
}

func TestBoxWithKey(t *testing.T) {
	n := startNAS(t)
	_, private, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	block, err := ssh.MarshalPrivateKey(private, "")
	must(t, err)
	key, err := ssh.NewSignerFromKey(private)
	must(t, err)
	n.lets = key.PublicKey()
	whole := strings.TrimSpace(string(pem.EncodeToMemory(block)))
	for name, secret := range map[string]string{"as in the file": whole, "without lines": strings.ReplaceAll(whole, "\n", "")} {
		b := &box{addr: n.addr, user: "backup", password: secret, hostKey: n.print}
		if err := b.Put(t.Context(), "file.enc", 3, func(_, _ int64) io.Reader { return strings.NewReader("abc") }); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n.asked.Load() != 0 {
		t.Error("the key was sent as a password")
	}
	locked, err := ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte("words"))
	must(t, err)
	for want, secret := range map[string]string{"key_locked": string(pem.EncodeToMemory(locked)), "bad_key": whole[:100]} {
		if _, err := readKey(strings.TrimSpace(secret)); !hasCode(err, want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
