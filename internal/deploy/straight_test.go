package deploy

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

func TestStarGoesStraight(t *testing.T) {
	b, fronts := newWeb(t), &fakeFronts{}
	w := b
	b.o.Fronts = fronts
	b.o.Drivers.Set(core.Place(core.DriverDocker, "srv_far"), newFar(b.good, "there"))
	ctx := context.Background()
	_, err := b.st.DB.Exec(`INSERT INTO servers (id, name, host, port, username, host_key, created_at) VALUES ('srv_far', 'Far', '203.0.113.99', 22, 'root', 'k', 1)`)
	b.must(err)
	records := map[string]string{"gocker-check.example.com": "203.0.113.10", "own.example.com": "198.51.100.7", "shop.example.com": "203.0.113.10"}
	b.o.PublicIPs = func(context.Context) []string { return []string{"203.0.113.10"} }
	b.o.LookupHost = func(_ context.Context, host string) ([]string, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if ip := records[host]; ip != "" {
			return []string{ip}, nil
		}
		return nil, nil
	}
	own := &tls.Certificate{Leaf: &x509.Certificate{NotAfter: time.Now().Add(time.Hour)}}
	certs := map[string]*tls.Certificate{}
	b.o.Kept = func(host string) *tls.Certificate { return certs[host] }
	watched := make(chan struct{}, 10)
	b.serverAnswers = func(context.Context, core.App, string) bool { watched <- struct{}{}; return false }

	far := b.addApp(func(a *core.App) { a.ServerID = "srv_far" }, nil, nil)
	near := b.addApp(nil, nil, nil)
	add := func(id, app, host string, https bool) string {
		b.must(b.st.AddDomain(ctx, core.Domain{ID: id, AppID: app, Host: host, HTTPS: https, Status: domainActive, CreatedAt: 1}))
		return "/apps/" + app + "/domains/" + id + "/straight"
	}
	star := add("dom_star", far.ID, "*.example.com", true)
	want := func(what, path, code string) {
		t.Helper()
		if _, got, _ := w.call("owner", "POST", path, `{"on":true}`); got != code {
			t.Errorf("%s: %q instead of %q", what, got, code)
		}
	}
	want("without a certificate", star, "straight_needs_certificate")
	certs["*.example.com"] = &tls.Certificate{Leaf: &x509.Certificate{NotAfter: time.Now().Add(-time.Hour)}}
	want("with one that has ended", star, "straight_needs_certificate")
	certs["*.example.com"] = own
	want("a name without a star", add("dom_plain", far.ID, "shop.example.org", true), "no_star")
	want("not secure", add("dom_open", far.ID, "*.example.net", false), "straight_needs_https")
	want("an app on the panel's machine", add("dom_near", near.ID, "*.example.info", true), "straight_needs_server")
	if _, got, _ := w.call("owner", "POST", "/apps/"+near.ID+"/domains", `{"host":"*.a.example.com","straight":true}`); got == "" {
		t.Error("added straight where it cannot work")
	}

	// Names of other apps that live on the same record would be lost; one with its own is not.
	add("dom_shop", near.ID, "shop.example.com", true)
	add("dom_own", near.ID, "own.example.com", true)
	add("dom_beside", far.ID, "beside.example.com", true)
	b.must(b.st.SetSetting(ctx, SettingAddress, baseName{Host: "example.com"}))
	read := func(v map[string]any) (p straightPlan) {
		raw, _ := json.Marshal(v)
		b.must(json.Unmarshal(raw, &p))
		return p
	}
	p := read(w.ok("owner", "POST", star, `{"on":true}`))
	if p.Done || p.DNS == nil || fmt.Sprint(p.DNS.Expected, p.DNS.Found) != "[203.0.113.99] [203.0.113.10]" || len(p.Lost) != 1 || !strings.HasPrefix(p.Lost[0], "shop.example.com") || p.News != "example.com" {
		t.Fatalf("what to know before: %+v %+v", p, p.DNS)
	}
	if b.domain(far.ID, "*.example.com").Straight {
		t.Fatal("switched on without a yes")
	}
	if p = read(w.ok("owner", "POST", star, `{"on":true,"sure":true}`)); !p.Done || !p.Item.Straight {
		t.Fatalf("%+v", p)
	}
	<-watched // the look at the record in the background has ended, and nothing else writes the state for five seconds
	if !slices.Contains(hostsOf(fronts.of("srv_far")), "*.example.com") {
		t.Errorf("the server does not know the name: %v", hostsOf(fronts.of("srv_far")))
	}
	d := b.domain(far.ID, "*.example.com")
	if status, why := b.starState(far, d); status != domainPending || why.EN != textStillHere.EN {
		t.Errorf("still leads here: %s %s", status, why.EN)
	}
	set := func(ip string) { b.mu.Lock(); records["gocker-check.example.com"] = ip; b.mu.Unlock() }
	set("198.51.100.200")
	if status, why := b.starState(far, d); status != domainActive || why.EN != textBehindProxy.EN {
		t.Errorf("behind a proxy: %s %s", status, why.EN)
	}
	set("203.0.113.99")
	if status, why := b.starState(far, d); status != domainActive || !why.IsZero() {
		t.Errorf("leads there: %s %s", status, why.EN)
	}

	// Its certificate cannot go while the server uses it, and nobody needs one for other names.
	covers := func(host string) func(string) bool { return func(h string) bool { return h == host } }
	if got, err := b.NeedCertificate(ctx, covers("*.example.com")); err != nil || len(got) != 1 {
		t.Errorf("needed by %v, %v", got, err)
	}
	if got, _ := b.NeedCertificate(ctx, covers("*.example.net")); len(got) != 0 {
		t.Errorf("needed by %v", got)
	}

	// When it ends, people hear of the certificate and not of ports.
	certs["*.example.com"] = &tls.Certificate{Leaf: &x509.Certificate{NotAfter: time.Now().Add(-time.Hour)}}
	asked := ""
	b.readLock = func(_ context.Context, host string) (lock, error) {
		asked = host
		return lock{}, &tls.CertificateVerificationError{Err: x509.CertificateInvalidError{Reason: x509.Expired}}
	}
	b.setDomain(ctx, "*.example.com", domainActive, core.Text{})
	b.checkLock(b.domain(far.ID, "*.example.com"))
	if d = b.domain(far.ID, "*.example.com"); asked != "gocker-check.example.com" || d.Status != domainError || !strings.Contains(d.LastError, "brought along") {
		t.Errorf("asked %q: %s %s", asked, d.Status, d.LastError)
	}

	// Back through the panel: the record leads to the server, which is said first.
	if p = read(w.ok("owner", "POST", star, `{"on":false}`)); p.Done || p.DNS == nil || p.DNS.Expected[0] != "203.0.113.10" {
		t.Fatalf("back: %+v", p)
	}
	w.ok("owner", "POST", star, `{"on":false,"sure":true}`)
	if slices.Contains(hostsOf(fronts.of("srv_far")), "*.example.com") {
		t.Error("the server still has the name")
	}
}
