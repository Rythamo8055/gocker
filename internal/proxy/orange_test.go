package proxy

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

// clouded is a proxy whose names lead to these addresses.
func clouded(t *testing.T, o Options, ips map[string]string) *Proxy {
	o.HTTPAddr, o.HTTPSAddr, o.CertDir = ":80", ":443", t.TempDir()
	p := New(o)
	p.certs.lookup = func(_ context.Context, host string) ([]string, error) {
		if ip := ips[host]; ip != "" {
			return []string{ip}, nil
		}
		return nil, errors.New("no answer")
	}
	p.https.up.Store(true)
	p.http.up.Store(true)
	return p
}

func TestVisitorsBehindCloudflare(t *testing.T) {
	var got http.Header
	p := clouded(t, Options{}, map[string]string{"orange.example.com": "104.16.1.1", "grey.example.com": "203.0.113.7"})
	p.Apply([]core.Route{route("a", backend(t, func(w http.ResponseWriter, r *http.Request) { got = r.Header; _, _ = io.WriteString(w, "app") }), secure("orange.example.com"), secure("grey.example.com"))})
	certify(t, p, "orange.example.com", "grey.example.com")
	for _, host := range []string{"orange.example.com", "grey.example.com"} {
		p.orange.ask(t.Context(), host)
	}
	visit := func(host, peer, client, proto string) int {
		got = http.Header{}
		return ask(p, "GET", "http://"+host+"/", func(r *http.Request) {
			r.RemoteAddr = peer
			r.Header.Set("Cf-Connecting-Ip", client)
			r.Header.Set("X-Forwarded-For", "192.0.2.66, "+client)
			r.Header.Set("X-Forwarded-Proto", proto)
		}).Code
	}
	const cloud, stranger = "172.68.1.2:4711", "203.0.113.9:4711"
	// With Cloudflare's mode “Flexible” the visitor is on https and Cloudflare comes here without: no endless redirects.
	if code := visit("orange.example.com", cloud, "198.51.100.7", "https"); code != 200 || got.Get("X-Real-Ip") != "198.51.100.7" || got.Get("X-Forwarded-Proto") != "https" || got.Get("Cf-Connecting-Ip") != "" {
		t.Errorf("%d, the app saw %v", code, got)
	}
	if code := visit("orange.example.com", cloud, "198.51.100.7", "http"); code != 308 {
		t.Errorf("a visitor without https: %d", code)
	}
	for what, code := range map[string]int{
		"a stranger who writes the same":          visit("orange.example.com", stranger, "198.51.100.7", "https"),
		"a program at Cloudflare for a grey name": visit("grey.example.com", cloud, "198.51.100.7", "https"),
		"an address of this machine":              visit("orange.example.com", cloud, "127.0.0.1", "https"),
		"an address of the own network":           visit("orange.example.com", cloud, "192.168.1.5", "https"),
		"no address":                              visit("orange.example.com", cloud, "", "https"),
	} {
		if code != 308 {
			t.Errorf("%s is believed: %d", what, code)
		}
	}
	// An answer that fails to come changes nothing.
	p.certs.lookup = func(context.Context, string) ([]string, error) { return nil, errors.New("away") }
	if !p.orange.ask(t.Context(), "orange.example.com") || p.orange.ask(t.Context(), "grey.example.com") {
		t.Error("forgotten without an answer")
	}
}

// Nobody can have us look up as many names as he likes.
func TestManyNamesBehindAStar(t *testing.T) {
	p := clouded(t, Options{}, map[string]string{"gocker-check.example.com": "104.16.1.1"})
	p.Apply([]core.Route{route("a", backend(t, says("app")), secure("*.example.com"))})
	certify(t, p, "*.example.com")
	for _, host := range []string{"a.example.com", "b.example.com", "c.example.com", "a.example.net"} {
		code := ask(p, "GET", "http://"+host+"/", func(r *http.Request) {
			r.RemoteAddr = "172.68.1.2:4711"
			r.Header.Set("Cf-Connecting-Ip", "198.51.100.7")
			r.Header.Set("X-Forwarded-Proto", "https")
		}).Code
		if want := map[bool]int{true: 200, false: 404}[host != "a.example.net"]; code != want {
			t.Errorf("%s: %d", host, code)
		}
	}
	p.orange.mu.Lock()
	defer p.orange.mu.Unlock()
	if len(p.orange.names) != 1 {
		t.Errorf("looked up %d names", len(p.orange.names))
	}
}

func TestCertificatesBehindCloudflare(t *testing.T) {
	ca := newAuthority(t, checkHTTP, checkTLS)
	p := clouded(t, Options{ACME: ca.client()}, map[string]string{"orange.example.com": "104.16.1.1", "grey.example.com": "203.0.113.7"})
	if got := p.checkKinds("orange.example.com"); !slices.Equal(got, []string{checkHTTP}) {
		t.Errorf("behind Cloudflare: %v", got) // the other check can only fail, and the authority counts that
	}
	if got := p.checkKinds("grey.example.com"); !slices.Equal(got, []string{checkTLS, checkHTTP}) {
		t.Errorf("straight here: %v", got)
	}
	ca.deny = "urn:ietf:params:acme:error:connection"
	why := func(host string) string {
		_, _, err := p.certs.ask(host)
		var counted *checksFailed
		if !errors.As(err, &counted) {
			t.Errorf("%s: the failed checks are lost: %v", host, err)
		}
		e, _ := explainCert(err)
		return e.Code
	}
	if got := why("orange.example.com"); got != "name_behind_cloudflare" {
		t.Error(got)
	}
	if got := why("grey.example.com"); got != "name_not_verified" {
		t.Error(got)
	}
	p.http.up.Store(false)
	if got := p.checkKinds("orange.example.com"); !slices.Equal(got, []string{checkTLS}) {
		t.Errorf("nothing else is open: %v", got)
	}
}
