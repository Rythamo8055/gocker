package proxy

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

func TestTextsArePacked(t *testing.T) {
	long := strings.Repeat("Hello there. ", 4000)
	addr := backend(t, func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("ETag", `"one"`)
		text := long
		switch r.URL.Path {
		case "/small":
			text = "Hello"
		case "/picture":
			h.Set("Content-Type", "image/png")
		case "/packed":
			h.Set("Content-Encoding", "br")
		case "/leave":
			h.Set("Cache-Control", "public, no-transform")
		case "/part":
			h.Set("Content-Range", "bytes 0-9/10")
			w.WriteHeader(http.StatusPartialContent)
		case "/events":
			h.Set("Content-Type", "text/event-stream")
		}
		_, _ = io.WriteString(w, text)
	})
	packed, usual := route("Packed", addr, plain("packed.example.com")), route("Usual", addr, plain("usual.example.com"))
	packed.Compress = true
	p := New(Options{HTTPAddr: ":80"})
	p.Apply([]core.Route{packed, usual})
	get := func(host, path, accept string) *httptest.ResponseRecorder {
		w, r := httptest.NewRecorder(), httptest.NewRequest("GET", path, nil)
		r.Host = host
		r.Header.Set("Accept-Encoding", accept)
		p.ServeHTTP(w, r)
		return w
	}
	for range 2 { // the second time with a packer that was used before
		w := get("packed.example.com", "/", "br, gzip")
		if h := w.Header(); h.Get("Content-Encoding") != "gzip" || h.Get("Content-Length") != "" || h.Get("Vary") != "Accept-Encoding" || h.Get("ETag") != `W/"one"` || w.Body.Len() > len(long)/10 {
			t.Fatalf("%v, %d bytes", w.Header(), w.Body.Len())
		}
		z, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		if text, err := io.ReadAll(z); err != nil || string(text) != long {
			t.Fatalf("%d bytes came out, %v", len(text), err)
		}
	}
	for _, c := range [][3]string{{"usual.example.com", "/", "gzip"}, {"packed.example.com", "/", ""}, {"packed.example.com", "/", "gzip;q=0, *"}, {"packed.example.com", "/small", "gzip"},
		{"packed.example.com", "/picture", "gzip"}, {"packed.example.com", "/packed", "gzip"}, {"packed.example.com", "/leave", "gzip"}, {"packed.example.com", "/part", "gzip"}, {"packed.example.com", "/events", "gzip"}} {
		if w := get(c[0], c[1], c[2]); w.Header().Get("Content-Encoding") == "gzip" || w.Header().Get("ETag") != `"one"` {
			t.Errorf("%v: %v", c, w.Header())
		}
	}
}

// What an app says in pieces must reach the visitor in pieces.
func TestPackedStreamGoesOutAtOnce(t *testing.T) {
	next := make(chan struct{})
	addr := backend(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "one\n")
		w.(http.Flusher).Flush()
		<-next
		_, _ = io.WriteString(w, "two\n")
	})
	r := route("Slow", addr, plain("slow.example.com"))
	r.Compress = true
	p := New(Options{HTTPAddr: ":80"})
	p.Apply([]core.Route{r})
	srv := httptest.NewServer(p)
	defer srv.Close()
	q, _ := http.NewRequest("GET", srv.URL, nil)
	q.Host = "slow.example.com"
	q.Header.Set("Accept-Encoding", "gzip")
	a, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Body.Close()
	z, err := gzip.NewReader(a.Body)
	if err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewReader(z)
	if s, err := lines.ReadString('\n'); s != "one\n" || err != nil {
		t.Fatalf("%q %v", s, err)
	}
	close(next)
	if s, err := io.ReadAll(lines); string(s) != "two\n" || err != nil {
		t.Fatalf("%q %v", s, err)
	}
}

func TestSafetyHeaders(t *testing.T) {
	addr := backend(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/own":
			w.Header().Set("Strict-Transport-Security", "max-age=1")
			w.Header().Set("X-Frame-Options", "DENY")
		case "/policy":
			w.Header().Set("Content-Security-Policy", "default-src 'self'; Frame-Ancestors https://a.example.com")
		}
	})
	r := route("Safe", addr, plain("safe.example.com"))
	r.HSTS, r.NoFrames = true, true
	p := New(Options{HTTPAddr: ":80"})
	p.Apply([]core.Route{r})
	for _, c := range []struct {
		path         string
		tls          bool
		stay, frames string
	}{{"/", true, core.StayHTTPS, core.OwnFrames}, {"/", false, "", core.OwnFrames}, {"/own", true, "max-age=1", "DENY"}, {"/policy", true, core.StayHTTPS, ""}} {
		url := "http://safe.example.com" + c.path
		if c.tls {
			url = "https://safe.example.com" + c.path // httptest sets TLS then
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		if stay, frames := w.Header().Get("Strict-Transport-Security"), w.Header().Get("X-Frame-Options"); stay != c.stay || frames != c.frames {
			t.Errorf("%s over TLS %v: %q, %q", c.path, c.tls, stay, frames)
		}
	}
}
