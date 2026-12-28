package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

type notes struct {
	all  bool
	list []Entry
}

func (n *notes) Wants(stopped bool) bool { return n.all || stopped }
func (n *notes) Note(e Entry)            { n.list = append(n.list, e) }

func TestLog(t *testing.T) {
	app := httptest.NewServer(says("hello"))
	defer app.Close()
	n, g := &notes{}, &guard{}
	host := func(name string) func() string { return func() string { return name } }
	p := New(Options{HTTPAddr: "127.0.0.1:0", HTTPSAddr: "off", CertDir: t.TempDir(), Shield: g, Log: n, PanelHost: host("panel.example.com"), Panel: says("panel"), HookHost: host("hooks.example.com"), Hooks: says("ok")})
	target := strings.TrimPrefix(app.URL, "http://")
	p.Apply([]core.Route{route("shop", target, plain("shop.example.com"), plain("x.example.com")), route("cart", target, below("x.example.com", "/shop", true))})

	ask(p, "GET", "http://shop.example.com/a", nil)
	if len(n.list) != 0 {
		t.Fatalf("nobody wanted that: %+v", n.list)
	}
	g.stop = Banned
	ask(p, "GET", "http://shop.example.com/a", nil)
	if len(n.list) != 1 || n.list[0].Stopped != Banned || n.list[0].Status != http.StatusForbidden || n.list[0].AppID != "app_shop" {
		t.Fatalf("%+v", n.list)
	}
	g.stop, n.all, n.list = Pass, true, nil
	ask(p, "POST", "http://x.example.com/shop/cart?key=secret", nil)
	ask(p, "GET", "http://nobody.example.com/", nil)
	ask(p, "GET", "http://panel.example.com/", nil)
	ask(p, "GET", "http://hooks.example.com/hooks/abc", nil)
	if len(n.list) != 2 {
		t.Fatalf("%+v", n.list)
	}
	if e := n.list[0]; e.Path != "/shop/cart" || e.AppID != "app_cart" || e.Method != "POST" || e.Host != "x.example.com" || e.Status != 200 || e.Bytes != 5 || e.Addr.String() != "203.0.113.9" || e.Took < 0 { // the clock of Windows stands still for such a short time
		t.Errorf("%+v", e)
	}
	if e := n.list[1]; e.AppID != "" || e.Status != 404 {
		t.Errorf("%+v", e)
	}
	n.list = nil
	w := httptest.NewRecorder()
	q := httptest.NewRequest("GET", "http://whatever/b", nil)
	q.Header.Set("Cf-Connecting-Ip", "198.51.100.4")
	p.Tunneled("app_shop").ServeHTTP(w, q)
	if len(n.list) != 1 || n.list[0].Addr.String() != "198.51.100.4" || n.list[0].AppID != "app_shop" {
		t.Errorf("through a tunnel: %+v", n.list)
	}
}
