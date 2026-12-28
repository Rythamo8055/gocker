package shield

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

// The countries of a few machines are found without keeping the whole list in memory, and are asked for only once.
func TestCountryOfAMachine(t *testing.T) {
	s, c, _ := service(t)
	s.few = 4
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.URL.RawQuery != "" {
			t.Errorf("something was sent along: %s", r.URL)
		}
		_, _ = w.Write([]byte(map[string]string{"/4": tiny4, "/6": tiny6}[r.URL.Path]))
	}))
	defer srv.Close()
	s.sources = []source{{srv.URL + "/4", srv.URL + "/6"}}
	find := func(addr string) string {
		t.Helper()
		a := netip.MustParseAddr(addr)
		s.Country(a)
		for range 200 {
			s.places.mu.Lock()
			busy := s.places.busy
			s.places.mu.Unlock()
			if !busy {
				return s.Country(a)
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("it never ended")
		return ""
	}
	for addr, want := range map[string]string{"9.0.0.7": "DE", "::ffff:1.0.0.1": "TR", "2001:db8:2::5": "CN", "9.0.1.1": ""} {
		if got := find(addr); got != want {
			t.Errorf("%s: %q, want %q", addr, got, want)
		}
	}
	if s.geo != nil {
		t.Error("the whole list stays in memory")
	}
	if asked.Load() != 2 {
		t.Errorf("the list was fetched with %d requests, want 2", asked.Load())
	}
	for _, inside := range []string{"192.168.1.5", "127.0.0.1", "10.0.0.1", "fe80::1"} {
		if s.Country(netip.MustParseAddr(inside)) != "" || s.places.busy {
			t.Errorf("%s is looked up", inside)
		}
	}

	// A new start still knows it, without any list.
	next, err := New(s.o)
	if err != nil {
		t.Fatal(err)
	}
	next.now, next.sources = s.now, nil
	if got := next.Country(netip.MustParseAddr("9.0.0.7")); got != "DE" {
		t.Errorf("after a restart: %q", got)
	}

	// While nothing can be fetched the old answer stays, and nobody asks again and again.
	srv.Close()
	c.add(placeLasts + time.Hour)
	before := asked.Load()
	if got := find("9.0.0.7"); got != "DE" || asked.Load() != before {
		t.Errorf("%q", got)
	}
}
