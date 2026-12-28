// Package recent keeps the newest requests, the newest requests that were stopped, and the newest lines of Gocker's own
// log, so that people can look at them in the panel. All of it is only in memory and is gone after a restart.
package recent

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/proxy"
	"github.com/boracomet/gocker/internal/store"
)

const (
	maxRequests = 2000
	maxStopped  = 500
	maxLines    = 1000

	setting = "logs.requests"
)

// ring holds the newest things of one kind. Its memory grows with what comes in, up to max.
type ring[T any] struct {
	mu   sync.Mutex
	max  int
	list []T
	at   int   // where the next one goes once the list is full
	n    int64 // how many there were in all; the number of the newest
}

func (r *ring[T]) add(x T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.n++
	if len(r.list) < r.max {
		r.list = append(r.list, x)
		return
	}
	r.list[r.at] = x
	r.at = (r.at + 1) % r.max
}

// after returns what came after number n, the oldest first, and the number of the newest.
func (r *ring[T]) after(n int64) ([]T, int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n < 0 || n > r.n {
		n = 0
	}
	k := int(min(r.n-n, int64(len(r.list))))
	out := make([]T, 0, k)
	for i := len(r.list) - k; i < len(r.list); i++ {
		out = append(out, r.list[(r.at+i)%len(r.list)])
	}
	return out, r.n
}

func (r *ring[T]) clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.list, r.at = nil, 0
}

// Request is one line of the lists of requests.
type Request struct {
	At      int64  `json:"at"`
	Address string `json:"address"`
	AppID   string `json:"appId"` // "" when no app has this name
	Method  string `json:"method"`
	Host    string `json:"host"`
	Path    string `json:"path"` // without what follows the "?", which can hold keys and names
	Status  int    `json:"status"`
	Took    int64  `json:"ms"`
	Bytes   int64  `json:"bytes"`
	Stopped string `json:"stopped"` // "banned", "country", "fast", "check", or "" when nobody stopped it
}

// Line is one line of Gocker's own log.
type Line struct {
	At    int64  `json:"at"`
	Level string `json:"level"`
	Text  string `json:"text"`
}

// own is the log of this program. It is kept from the first line on, before there is a Service.
var own = ring[Line]{max: maxLines}

// Service implements httpx.Module and proxy.Log.
type Service struct {
	st       *store.Store
	audit    core.Auditor
	begun    int64
	on       atomic.Bool
	saving   sync.Mutex
	requests ring[Request]
	stopped  ring[Request]
}

func New(st *store.Store, audit core.Auditor) (*Service, error) {
	s := &Service{st: st, audit: audit, begun: time.Now().UnixMilli(), requests: ring[Request]{max: maxRequests}, stopped: ring[Request]{max: maxStopped}}
	var on bool
	if _, err := st.Setting(context.Background(), setting, &on); err != nil {
		return nil, err
	}
	s.on.Store(on)
	return s, nil
}

var reasons = map[proxy.Stop]string{proxy.Banned: "banned", proxy.Abroad: "country", proxy.TooFast: "fast", proxy.Prove: "check"}

// Wants implements proxy.Log.
func (s *Service) Wants(stopped bool) bool { return stopped || s.on.Load() }

// Note implements proxy.Log.
func (s *Service) Note(e proxy.Entry) {
	x := Request{At: time.Now().UnixMilli(), Address: e.Addr.String(), AppID: e.AppID, Method: short(e.Method, 16), Host: short(e.Host, 120), Path: short(e.Path, 300),
		Status: e.Status, Took: e.Took.Milliseconds(), Bytes: e.Bytes, Stopped: reasons[e.Stopped]}
	if !e.Addr.IsValid() {
		x.Address = ""
	}
	if x.Stopped != "" {
		s.stopped.add(x)
	}
	if s.on.Load() {
		s.requests.add(x)
	}
}

// short copies a text, so that the rest of the request does not stay in memory with it, and takes out what could break
// a line in two.
func short(s string, most int) string {
	cut := len(s) > most
	if cut {
		s = s[:most]
	}
	s = strings.Clone(strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return '\uFFFD'
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD")))
	if cut {
		s += "…"
	}
	return s
}

// Routes implements httpx.Module. The lists are about every app and its visitors, so they are for people who may do
// everything.
func (s *Service) Routes(_, api *gin.RouterGroup) {
	g := api.Group("/logs", httpx.Need(core.CapAll))
	g.GET("/requests", func(c *gin.Context) { show(s, c, &s.requests, gin.H{"on": s.on.Load()}) })
	g.PUT("/requests", s.turn)
	g.GET("/stopped", func(c *gin.Context) { show(s, c, &s.stopped, gin.H{}) })
	g.GET("/panel", func(c *gin.Context) { show(s, c, &own, gin.H{}) })
}

// show answers with what is newer than ?after. since changes with every start of Gocker, when the numbers begin anew.
func show[T any](s *Service, c *gin.Context, r *ring[T], out gin.H) {
	after, _ := strconv.ParseInt(c.Query("after"), 10, 64)
	if c.Query("since") != strconv.FormatInt(s.begun, 10) {
		after = 0
	}
	out["items"], out["last"] = r.after(after)
	out["since"] = s.begun
	httpx.OK(c, out)
}

func (s *Service) turn(c *gin.Context) {
	var in struct {
		On *bool `json:"on"`
	}
	if !httpx.Bind(c, &in) {
		return
	}
	if in.On == nil {
		httpx.Fail(c, core.Bad("on", "bad_request", core.T("Say whether it is on or off.", "Açık mı kapalı mı olacağını belirtin.")))
		return
	}
	s.saving.Lock()
	defer s.saving.Unlock()
	if err := s.st.SetSetting(c.Request.Context(), setting, *in.On); err != nil {
		httpx.Fail(c, err)
		return
	}
	if s.on.Swap(*in.On) != *in.On {
		s.audit.Record(c.Request.Context(), httpx.User(c), "requests.update", "logs", "requests", map[string]any{"on": *in.On})
	}
	if !*in.On {
		s.requests.clear()
	}
	httpx.OK(c, gin.H{"on": *in.On})
}

// Keep returns a handler that also remembers the newest lines for the panel.
func Keep(h slog.Handler) slog.Handler { return keeper{Handler: h} }

type keeper struct {
	slog.Handler
	before, group string
}

func (k keeper) Handle(ctx context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString(r.Message)
	b.WriteString(k.before)
	r.Attrs(func(a slog.Attr) bool { write(&b, k.group, a); return true })
	own.add(Line{At: r.Time.UnixMilli(), Level: strings.ToLower(r.Level.String()), Text: short(b.String(), 1000)})
	return k.Handler.Handle(ctx, r)
}

func (k keeper) WithAttrs(list []slog.Attr) slog.Handler {
	var b strings.Builder
	for _, a := range list {
		write(&b, k.group, a)
	}
	return keeper{k.Handler.WithAttrs(list), k.before + b.String(), k.group}
}

func (k keeper) WithGroup(name string) slog.Handler {
	if name == "" {
		return k
	}
	return keeper{k.Handler.WithGroup(name), k.before, k.group + name + "."}
}

func write(b *strings.Builder, group string, a slog.Attr) {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		if a.Key != "" {
			group += a.Key + "."
		}
		for _, x := range v.Group() {
			write(b, group, x)
		}
		return
	}
	if a.Equal(slog.Attr{}) {
		return
	}
	text := v.String()
	if text == "" || strings.ContainsAny(text, " \"=\n\t") {
		text = strconv.Quote(text)
	}
	b.WriteString(" " + group + a.Key + "=" + text)
}
