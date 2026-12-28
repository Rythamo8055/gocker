package proxy

import (
	"net/http"
	"net/netip"
	"time"
)

// Log hears about every request to an app, also about those that did not get through. Both methods are called by many at
// once and must be quick. Requests to the panel itself and to its webhooks are not told.
type Log interface {
	Wants(stopped bool) bool
	Note(Entry)
}

// Entry is one request. Its texts belong to the request: whoever keeps them makes a copy.
type Entry struct {
	Addr    netip.Addr // may be not valid, for visitors of a tunnel that does not say who they are
	AppID   string     // "" when no app has this name
	Method  string
	Host    string
	Path    string
	Status  int // 0 when the visitor left before an answer
	Bytes   int64
	Took    time.Duration
	Stopped Stop // Pass when the shield let him through
}

// noted tells the log about a request that is over. The path is that of the visitor: r is not changed on its way to an app.
func (p *Proxy) noted(w *answer, r *http.Request, from netip.Addr, begin time.Time) {
	if w.silent || !p.o.Log.Wants(w.stopped != Pass) {
		return
	}
	status := w.status
	if w.taken {
		status = http.StatusSwitchingProtocols
	}
	p.o.Log.Note(Entry{Addr: from.WithZone(""), AppID: w.app, Method: r.Method, Host: cleanHost(r.Host), Path: r.URL.Path, Status: status, Bytes: w.sent, Took: time.Since(begin), Stopped: w.stopped})
}
