package proxy

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

const (
	orangeFor  = 10 * time.Minute // how long an answer of the DNS counts
	orangeWait = 3 * time.Second  // how long the first visitor of a name waits for it
)

// orange knows which of our names lead to Cloudflare, which then passes the visitors on ("orange cloud"). Cloudflare says
// who a visitor is, but an address of Cloudflare alone proves nothing: a program that somebody runs there can ask for a
// name that leads straight to us, and write whatever it likes into the request. Not for a name that leads to Cloudflare:
// there Cloudflare itself writes who it was.
type orange struct {
	lookup func(ctx context.Context, host string) ([]string, error)

	mu    sync.Mutex
	names map[string]*orangeName
}

type orangeName struct {
	yes  bool
	at   time.Time // of the answer, zero while there is none
	busy bool
}

// behind tells whether a name leads to Cloudflare. Only the first one who asks has to wait for the DNS.
func (o *orange) behind(host string) bool {
	o.mu.Lock()
	n := o.names[host]
	if n == nil {
		n = &orangeName{}
		o.names[host] = n
	}
	yes, first, age := n.yes, n.at.IsZero(), time.Since(n.at)
	start := !n.busy && (first || age > orangeFor || age < 0)
	n.busy = n.busy || start
	o.mu.Unlock()
	if first {
		ctx, cancel := context.WithTimeout(context.Background(), orangeWait)
		defer cancel()
		return o.ask(ctx, host)
	}
	if start {
		go o.ask(context.Background(), host)
	}
	return yes
}

// ask looks the name up. Without an answer it stays with what it knew.
func (o *orange) ask(ctx context.Context, host string) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ips, err := o.lookup(ctx, host)
	o.mu.Lock()
	defer o.mu.Unlock()
	n := o.names[host]
	if n == nil {
		n = &orangeName{}
		o.names[host] = n
	}
	n.busy, n.at = false, time.Now()
	if err == nil {
		n.yes = core.AtCloudflare(ips...)
	}
	return n.yes
}

// fromCloudflare reads who a visitor is that Cloudflare passes on, when the name he asks for leads there.
func (p *Proxy) fromCloudflare(peer netip.Addr, r *http.Request) (visitor, bool) {
	if !core.Within(core.Cloudflare, peer) {
		return visitor{}, false
	}
	a, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("Cf-Connecting-Ip")))
	if a = a.Unmap().WithZone(""); err != nil || !a.IsGlobalUnicast() || a.IsPrivate() {
		return visitor{}, false
	}
	if host := p.recorded(cleanHost(r.Host)); host == "" || !p.orange.behind(host) {
		return visitor{}, false
	}
	return visitor{addr: a, secure: r.TLS != nil || strings.EqualFold(last(r.Header.Values("X-Forwarded-Proto")), "https")}, true
}

// recorded is the name to look up for a host, "" when it is none of ours. All names that only a star covers count as one:
// otherwise a stranger could have us ask for as many as he likes.
func (p *Proxy) recorded(host string) string {
	t := p.table.Load()
	switch {
	case t == nil || host == "":
		return ""
	case t.hosts[host] != nil || host == p.statusHost():
		return host
	case t.hosts[core.StarOf(host)] != nil:
		return "gocker-check" + strings.TrimPrefix(core.StarOf(host), "*")
	}
	return ""
}
