package cli

import (
	"strings"
	"testing"
)

func TestDomainJSONRefusesMutations(t *testing.T) {
	f := newFake(t)
	signIn(t, f)
	f.json("GET /apps/app_blog/domains", `{"items":[{"id":"dom_1","host":"www.example.com","path":"","status":"active","lastError":""}]}`)
	f.json("DELETE /apps/app_blog/domains/dom_1", `{}`)

	gocker(t, "domain", "blog", "--json").want(t, 0, `"host": "www.example.com"`)
	gocker(t, "domain", "blog", "--remove", "www.example.com", "--json").want(t, 2, "--json only works when nothing is changed")
	gocker(t, "domain", "blog", "new.example.com", "--json").want(t, 2, "--json only works when nothing is changed")

	for _, r := range f.requests() {
		if strings.HasPrefix(r, "POST /apps/app_blog/domains") || strings.HasPrefix(r, "DELETE /apps/app_blog/domains") {
			t.Errorf("mutation sent despite --json refusal: %s", r)
		}
	}

	gocker(t, "domain", "blog", "--remove", "www.example.com").want(t, 0, "does not lead to Blog any more")
	var deleted bool
	for _, r := range f.requests() {
		if r == "DELETE /apps/app_blog/domains/dom_1" {
			deleted = true
		}
	}
	if !deleted {
		t.Errorf("expected DELETE request, got %v", f.requests())
	}
}
