package runtime

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// What others run is listed with what it uses. Ours is left out, and nothing is ever changed.
func TestBystanders(t *testing.T) {
	f := newFakeEngine(t)
	id := func(c string) string { return strings.Repeat(c, 64) }
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			fmt.Fprintf(w, `[
				{"Id":%q,"Names":["/shop-db-1"],"Image":"postgres:17","State":"running","Status":"Up 2 days","Labels":{"com.docker.compose.project":"shop"},
				 "Ports":[{"IP":"127.0.0.1","PrivatePort":5432,"PublicPort":5432,"Type":"tcp"},{"PrivatePort":9999,"Type":"tcp"}]},
				{"Id":%q,"Names":["/cache"],"Image":"redis","State":"running","Status":"Up","Labels":null,
				 "Ports":[{"IP":"0.0.0.0","PrivatePort":6379,"PublicPort":6379,"Type":"tcp"},{"IP":"::","PrivatePort":6379,"PublicPort":6379,"Type":"tcp"}]},
				{"Id":%q,"Names":["/old"],"Image":"busybox","State":"exited","Status":"Exited (0)","Labels":{},"Ports":[]},
				{"Id":%q,"Names":["/gone"],"Image":"busybox","State":"running","Status":"Up","Labels":{},"Ports":[]}]`, id("a"), id("b"), id("c"), id("d"))
		case strings.HasSuffix(r.URL.Path, id("d")+"/stats"):
			http.Error(w, `{"message":"no such container"}`, http.StatusNotFound)
		case strings.HasSuffix(r.URL.Path, "/stats"):
			n := int64(reads.Add(1) - 1)
			at := time.Unix(1_800_000_000, 0).Add(time.Duration(n/2) * time.Second) // two containers are read each time
			fmt.Fprintf(w, `{"read":%q,"cpu_stats":{"cpu_usage":{"total_usage":%d}},"memory_stats":{"usage":3000,"stats":{"inactive_file":1000}}}`, at.Format(time.RFC3339Nano), n/2*250_000_000)
		default:
			f.ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	d := f.driverAt(srv.URL)
	d.sampleGap, d.cli = time.Millisecond, func(ctxT) string { return "" }
	got, err := d.Bystanders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].Name != "cache" || got[1].Name != "gone" || got[2].Name != "old" || got[3].Name != "shop-db-1" || got[3].Group != "shop" {
		t.Fatalf("%+v", got)
	}
	if fmt.Sprint(got[0].Ports, got[2].Ports, got[3].Ports) != "[6379/tcp] [] [127.0.0.1:5432/tcp]" {
		t.Errorf("%v %v %v", got[0].Ports, got[2].Ports, got[3].Ports)
	}
	if got[0].CPU != 25 || got[0].MemoryBytes != 2000 || got[1].CPU != -1 || got[2].CPU != -1 {
		t.Errorf("%+v", got)
	}

	// Ours are not among them.
	s, own := newStreet(t)
	s.moveIn("theirs", false, `{"Config":{"Labels":{}}}`)
	_, panel, err := own.connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.moveIn("ours", false, fmt.Sprintf(`{"Config":{"Labels":{%q:%q,%q:"true"}}}`, labelPanel, panel, labelManaged))
	if got, err = own.Bystanders(t.Context()); err != nil || len(got) != 1 || got[0].Name != "theirs" {
		t.Errorf("%+v %v", got, err)
	}
}
