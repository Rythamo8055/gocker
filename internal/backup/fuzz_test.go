package backup

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// FuzzWebDAV lets a storage answer whatever it likes: every name it tells must stay in the folder that was asked for.
func FuzzWebDAV(f *testing.F) {
	f.Add(`<d:multistatus xmlns:d="DAV:"><d:response><d:href>/dav/a%2F..%2Fb</d:href><d:propstat><d:prop><d:getcontentlength>3</d:getcontentlength></d:prop></d:propstat></d:response></d:multistatus>`)
	f.Add(`<multistatus><response><href>..</href><propstat><prop><getcontentlength>1</getcontentlength></prop></propstat></response></multistatus>`)
	var says string
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(says))
	}))
	f.Cleanup(far.Close)
	base, _ := url.Parse(far.URL)
	d := newDAV(base, "a", "b", "")
	d.base.Scheme = "http"
	f.Fuzz(func(t *testing.T, answer string) {
		says = answer
		all, _ := d.List(t.Context(), "here/", 100)
		for _, o := range all {
			if name, ok := strings.CutPrefix(o.Key, "here/"); !ok || strings.Contains(name, "/") || name == ".." {
				t.Errorf("%q", o.Key)
			}
		}
	})
}
