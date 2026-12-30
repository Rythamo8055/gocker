package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLanguageIsPackedOnce(t *testing.T) {
	h := Handler(false).(*handler)
	ask := func(etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/assets/lang/de.json", nil)
		r.Header.Set("Accept-Encoding", "gzip")
		r.Header.Set("If-None-Match", etag)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	first := ask("")
	if first.Code != http.StatusOK || first.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("first answer: %d %v", first.Code, first.Header())
	}
	kept := h.cache["assets/lang/de.json"]
	if again := ask(first.Header().Get("ETag")); again.Code != http.StatusNotModified {
		t.Fatalf("an unchanged language was answered with %d", again.Code)
	}
	if h.cache["assets/lang/de.json"] != kept {
		t.Fatal("the language was packed again")
	}
	h.cache["assets/lang/de.json"] = &file{raw: []byte("{}"), etag: `"old"`} // as if another one had been fetched since
	if w := ask(`"old"`); w.Code != http.StatusOK || w.Header().Get("ETag") != kept.etag {
		t.Fatalf("a changed language was answered with %d %s", w.Code, w.Header().Get("ETag"))
	}
}
