package proxy

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

type tunneled struct{} // marks a request that came through a tunnel

// Tunneled answers for one app, whatever name the visitor used. It belongs behind a tunnel that ends on this machine,
// so nobody can reach another app or the panel that way. Whoever runs the other end of the tunnel is believed when it
// tells who the visitor is.
func (p *Proxy) Tunneled(appID string) http.Handler {
	return p.behindTunnel(func(t *table, _ *http.Request) *place {
		if a := t.apps[appID]; a != nil {
			return &place{app: a}
		}
		return nil
	})
}

// TunneledNames answers for every name that leads through the permanent tunnel, and for no other.
func (p *Proxy) TunneledNames() http.Handler {
	apps := p.tunneledApps()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if host := cleanHost(r.Host); host != "" && host == p.tunnelHost() && p.o.Panel != nil {
			p.tunneledPanel(w, r, host)
			return
		}
		apps.ServeHTTP(w, r)
	})
}

// tunneledPanel shows the panel. It goes by the connection alone, never by a header, so it gets the connection the visitor
// has with Cloudflare: his address, over https.
func (p *Proxy) tunneledPanel(rw http.ResponseWriter, r *http.Request, host string) {
	w := newAnswer(rw, p.stall)
	defer w.finish(r.ContentLength != 0)
	v := fromTunnel(r)
	switch {
	case r.URL.Opaque != "" || !strings.HasPrefix(r.URL.Path, "/") || !goodHost(r.Host),
		!v.addr.IsGlobalUnicast() || v.addr.IsPrivate(): // the panel trusts this machine and the own network more
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	case !v.secure:
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusPermanentRedirect)
		return
	}
	from := p.home(v.addr)
	if !p.requests.enter(from) {
		showPage(w, r, pageBusy())
		return
	}
	defer p.requests.leave(from)
	to := r.WithContext(r.Context())
	to.RemoteAddr, to.TLS = net.JoinHostPort(v.addr.String(), "443"), &tls.ConnectionState{}
	p.o.Panel.ServeHTTP(w, to)
}

func (p *Proxy) tunneledApps() http.Handler {
	return p.behindTunnel(func(t *table, r *http.Request) *place {
		if to := p.find(t, cleanHost(r.Host)); to != nil && to.tunnel {
			return to.at(r.URL.Path)
		}
		return nil
	})
}

func (p *Proxy) behindTunnel(find func(*table, *http.Request) *place) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w := newAnswer(rw, p.stall)
		defer w.finish(r.ContentLength != 0)
		if r.URL.Opaque != "" || !strings.HasPrefix(r.URL.Path, "/") || !goodHost(r.Host) {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), tunneled{}, true))
		addr := p.visitor(r).addr
		if p.o.Log != nil {
			defer p.noted(w, r, addr, time.Now())
		}
		from := p.home(addr)
		if !p.requests.enter(from) {
			showPage(w, r, pageBusy())
			return
		}
		defer p.requests.leave(from)
		t := p.table.Load()
		if t == nil {
			showPage(w, r, pageStarting())
			return
		}
		if to := find(t, r); to != nil {
			p.lead(w, r, to.app)
		} else {
			showPage(w, r, pageUnknown())
		}
	})
}

// fromTunnel reads what Cloudflare tells about a visitor. Without an address he counts as nobody in particular.
func fromTunnel(r *http.Request) visitor {
	v := visitor{secure: strings.EqualFold(last(r.Header.Values("X-Forwarded-Proto")), "https")}
	if a, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("Cf-Connecting-Ip"))); err == nil {
		v.addr = a.Unmap().WithZone("")
	}
	return v
}
