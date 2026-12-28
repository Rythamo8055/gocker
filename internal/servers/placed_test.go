package servers

import (
	"net/netip"
	"testing"
)

func TestPlaced(t *testing.T) {
	s := &Service{}
	if a, c := s.placed("203.0.113.7", nil); a != "203.0.113.7" || c != "" {
		t.Error(a, c)
	}
	s.Country = func(a netip.Addr) string {
		return map[string]string{"203.0.113.7": "DE", "2001:db8::7": "FI"}[a.String()]
	}
	for _, x := range []struct {
		host          string
		public        []string
		address, code string
	}{
		{"203.0.113.7", nil, "203.0.113.7", "DE"},
		{"box.example.com", []string{"203.0.113.7", "2001:db8::7"}, "203.0.113.7", "DE"},
		{"box.example.com", nil, "", ""},
		{"192.168.1.5", []string{"2001:db8::7"}, "192.168.1.5", "FI"},
		{"", nil, "", ""},
	} {
		if a, c := s.placed(x.host, x.public); a != x.address || c != x.code {
			t.Errorf("%s: %q %q, want %q %q", x.host, a, c, x.address, x.code)
		}
	}
}
