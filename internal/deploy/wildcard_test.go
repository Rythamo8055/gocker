package deploy

import (
	"context"
	"crypto/tls"
	"slices"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

func hostsOf(routes []core.Route) []string {
	var out []string
	for _, r := range routes {
		for _, h := range r.Hosts {
			out = append(out, h.Host)
		}
	}
	return out
}

func TestWildcardStraightRouting(t *testing.T) {
	b, _, _, _ := twoMachines(t)
	ctx := context.Background()
	own := &tls.Certificate{}
	certs := map[string]*tls.Certificate{}
	b.o.Kept = func(host string) *tls.Certificate { return certs[host] }

	far := b.addApp(func(a *core.App) { a.ServerID = "srv_far" }, nil, nil)
	plainApp := b.addApp(func(a *core.App) { a.ServerID = "srv_far" }, nil, nil)

	// 1. Switch off: wildcard stays on panel even with own cert.
	certs["*.example.com"] = own
	b.must(b.st.AddDomain(ctx, core.Domain{
		ID: "d_star_off", AppID: far.ID, Host: "*.example.com", HTTPS: true, Straight: false, Status: domainPending, CreatedAt: 1,
	}))
	if b.straight(far, core.Domain{Host: "*.example.com", HTTPS: true, Straight: false}) {
		t.Fatal("switch off must keep wildcard on panel")
	}
	panelRoutes, farRoutes, err := b.routes(ctx)
	b.must(err)
	if !slices.Contains(hostsOf(panelRoutes), "*.example.com") {
		t.Fatalf("expected *.example.com on panel when straight=false, got panel=%v far=%v", hostsOf(panelRoutes), hostsOf(farRoutes["srv_far"]))
	}

	// 2. Switch on + own cert + plain name on same server: wildcard moves to far server only.
	_, err = b.st.DB.Exec(`UPDATE domains SET straight=1 WHERE id='d_star_off'`)
	b.must(err)
	b.must(b.st.AddDomain(ctx, core.Domain{
		ID: "d_plain", AppID: plainApp.ID, Host: "shop.example.com", HTTPS: true, Status: domainPending, CreatedAt: 2,
	}))
	if !b.straight(far, core.Domain{Host: "*.example.com", HTTPS: true, Straight: true}) {
		t.Fatal("switch on with own cert should go straight")
	}
	panelRoutes, farRoutes, err = b.routes(ctx)
	b.must(err)
	if slices.Contains(hostsOf(panelRoutes), "*.example.com") {
		t.Fatalf("*.example.com must leave panel when straight=true with own cert, got panel=%v", hostsOf(panelRoutes))
	}
	for _, want := range []string{"*.example.com", "shop.example.com"} {
		if !slices.Contains(hostsOf(farRoutes["srv_far"]), want) {
			t.Fatalf("expected %s on far server, got %v", want, hostsOf(farRoutes["srv_far"]))
		}
	}

	// 3. No own cert: falls back to straight() == false.
	delete(certs, "*.example.com")
	if b.straight(far, core.Domain{Host: "*.example.com", HTTPS: true, Straight: true}) {
		t.Fatal("wildcard without own cert must not go straight")
	}
	panelRoutes, _, err = b.routes(ctx)
	b.must(err)
	if !slices.Contains(hostsOf(panelRoutes), "*.example.com") {
		t.Fatalf("expected *.example.com back on panel without own cert, got %v", hostsOf(panelRoutes))
	}
	certs["*.example.com"] = own

	// 4. HTTP (no HTTPS) must not go straight.
	if b.straight(far, core.Domain{Host: "*.example.com", HTTPS: false, Straight: true}) {
		t.Fatal("wildcard without https must not go straight")
	}

	// 5. Tunnel must not go straight.
	if b.straight(far, core.Domain{Host: "*.example.com", HTTPS: true, Straight: true, Via: core.ViaTunnel}) {
		t.Fatal("tunnel wildcard must not go straight")
	}

	// 6. Compose app with service name obeys straight() with own cert.
	compose := b.addApp(func(a *core.App) {
		a.ServerID = "srv_far"
		a.Driver = core.DriverCompose
		a.Compose = core.Compose{File: "compose.yaml", Service: "web"}
	}, nil, nil)
	if b.straight(compose, core.Domain{Host: "*.compose.example.com", HTTPS: true, Straight: true, Service: "web", Port: 8080}) {
		t.Fatal("compose wildcard without own cert must not go straight")
	}
	certs["*.compose.example.com"] = own
	if !b.straight(compose, core.Domain{Host: "*.compose.example.com", HTTPS: true, Straight: true, Service: "web", Port: 8080}) {
		t.Fatal("compose wildcard with straight=true and own cert should go straight")
	}

	// 7. App spread across multiple machines must not go straight.
	spread := far
	spread.AlsoOn = core.Tags(core.OnPanel)
	if b.straight(spread, core.Domain{Host: "*.example.com", HTTPS: true, Straight: true}) {
		t.Fatal("multi-server app must not go straight")
	}
}
