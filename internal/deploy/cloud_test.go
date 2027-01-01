package deploy

import (
	"context"
	"strings"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

func TestBehindCloudflare(t *testing.T) {
	w := newWeb(t)
	n := &fakeNamer{at: map[string]string{}, more: []string{"example.org"}}
	app := w.addApp(nil, nil, nil)
	w.live(app.ID)
	a := "/apps/" + app.ID + "/domains"
	w.o.Names, w.o.Proxy, w.o.RecordIPs = n, fakeProxy{}, func(context.Context) []string { return []string{"203.0.113.7"} }
	w.o.LookupHost = func(context.Context, string) ([]string, error) { return []string{"203.0.113.7"}, nil }
	w.o.PublicIPs = func(context.Context) []string { return []string{"203.0.113.7"} }

	// The cloud waits for the certificate.
	w.ok("owner", "POST", a, `{"host":"a.example.com","via":"record","cloud":true}`)
	if d := w.domain(app.ID, "a.example.com"); !d.Cloud || n.cloudOf(d.Host) != "false false" {
		t.Fatalf("%+v, %s", d, n.cloudOf(d.Host))
	}
	w.OnCert("a.example.com", nil)
	w.until("it is behind Cloudflare", func() bool { return n.cloudOf("a.example.com") == "true true" })

	// Without the wish nobody touches it.
	w.ok("owner", "POST", a, `{"host":"b.example.com","via":"record"}`)
	w.OnCert("b.example.com", nil)
	b := w.domain(app.ID, "b.example.com")
	w.leadDue()
	if n.cloudOf("b.example.com") != "false false" {
		t.Error("switched on by itself")
	}
	// With a certificate it happens at once, and back again.
	w.ok("owner", "POST", a+"/"+b.ID+"/cloud", `{"on":true}`)
	if !w.domain(app.ID, b.Host).Cloud || n.cloudOf(b.Host) != "true true" {
		t.Error("not switched on")
	}
	w.ok("owner", "POST", a+"/"+b.ID+"/cloud", `{"on":false}`)
	if w.domain(app.ID, b.Host).Cloud || n.cloudOf(b.Host) != "true false" {
		t.Error("not switched off")
	}
	// Work in the background that began before that does not switch it on again.
	early := w.domain(app.ID, b.Host)
	early.Cloud = true
	if err := w.cloud(t.Context(), app, early); err != nil || n.cloudOf(b.Host) != "true false" {
		t.Errorf("an earlier wish came through: %v, %s", err, n.cloudOf(b.Host))
	}
	// What Cloudflare refuses is not kept.
	n.mu.Lock()
	n.refuse = core.Conflict("cloudflare_refused", core.T("no", "hayır"))
	n.mu.Unlock()
	w.refuse("owner", "POST", a+"/"+b.ID+"/cloud", `{"on":true}`, "cloudflare_refused")
	if w.domain(app.ID, b.Host).Cloud {
		t.Error("kept although it was refused")
	}
	// In the background the name goes on working and says what is wrong, until it works.
	w.ok("owner", "POST", a, `{"host":"c.example.com","via":"record","cloud":true}`)
	w.OnCert("c.example.com", nil)
	w.until("the trouble is told", func() bool {
		d := w.domain(app.ID, "c.example.com")
		return d.Status == domainActive && strings.Contains(d.LastError, textNoCloud.EN)
	})
	n.mu.Lock()
	n.refuse = nil
	n.mu.Unlock()
	w.until("it works after all", func() bool {
		w.leadDue()
		return w.domain(app.ID, "c.example.com").LastError == "" && n.cloudOf("c.example.com") == "true true"
	})

	// Where it cannot be.
	w.refuse("owner", "POST", a, `{"host":"x.example.org","via":"record","cloud":true}`, "no_cloud")
	w.refuse("owner", "POST", a, `{"host":"x.example.net","cloud":true}`, "domain_not_connected")
	w.refuse("owner", "POST", a, `{"host":"x.example.com","via":"record","https":false,"cloud":true}`, "cloud_needs_https")
	w.refuse("owner", "POST", a, `{"host":"x.example.com","via":"tunnel","cloud":true}`, "cloud_needs_https")
	w.refuse("owner", "POST", a, `{"host":"a.b.example.com","via":"record","cloud":true}`, "cloud_deep")
	w.ok("owner", "POST", a, `{"host":"a.b.example.com","via":"record","cloud":true,"sure":true}`)
	w.ok("owner", "POST", a, `{"host":"*.example.com","via":"record","cloud":true}`)

	// A record made by hand: an administrator may switch it, and nobody else.
	w.ok("owner", "POST", a, `{"host":"own.example.com","cloud":true}`)
	w.OnCert("own.example.com", nil)
	w.until("the one made by hand too", func() bool { return n.cloudOf("own.example.com") == "true true" })
	n.mu.Lock()
	if _, made := n.at["own.example.com"]; made {
		t.Error("a record was made for it")
	}
	n.mu.Unlock()
	dev := &core.Principal{UserID: "d"}
	n.everyone = true
	if err := w.mayCloud(dev, core.Domain{Host: "own.example.com", HTTPS: true}); !isCode(err, "domain_not_shared") {
		t.Error(err)
	}
	if err := w.mayCloud(dev, core.Domain{Host: "a.example.com", HTTPS: true, Via: core.ViaRecord}); err != nil {
		t.Error(err)
	}

	// Without the account the wish can still go.
	w.o.Names = nil
	d := w.domain(app.ID, "a.example.com")
	w.refuse("owner", "POST", a+"/"+d.ID+"/cloud", `{"on":true}`, "no_domains")
	w.ok("owner", "POST", a+"/"+d.ID+"/cloud", `{"on":false}`)
	if w.domain(app.ID, d.Host).Cloud {
		t.Error("the wish stays")
	}
}

func TestANameThatLeadsToCloudflare(t *testing.T) {
	b := newBench(t)
	app := b.addApp(nil, nil, nil)
	b.o.LookupHost = func(context.Context, string) ([]string, error) { return []string{"104.16.1.1", "2606:4700::1"}, nil }
	b.o.PublicIPs = func(context.Context) []string { return []string{"203.0.113.7"} }
	if r := b.checkDNSOf(bg, app, core.Domain{Host: "a.example.com", Via: core.ViaRecord}); !r.OK || !strings.Contains(r.Message.EN, "behind Cloudflare") {
		t.Errorf("our own record: %+v", r)
	}
	r := b.checkDNSOf(bg, app, core.Domain{Host: "a.example.com"})
	if r.OK || !strings.Contains(r.Message.EN, "orange cloud") {
		t.Errorf("a record made by hand: %+v", r)
	}
	// Without a certificate nothing else would ever tell that visitors get here.
	b.must(b.st.AddDomain(bg, core.Domain{ID: "dom_1", AppID: app.ID, Host: "a.example.com", Status: domainPending, CreatedAt: core.Now()}))
	b.noteDNS(bg, app, "dom_1", r)
	if d, _ := b.domain(bg, app, "dom_1"); d.Status != domainActive {
		t.Errorf("%+v", d)
	}
}
