package gitsrc

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

func TestTestsOfACommit(t *testing.T) {
	const mark = `{"context":"gocker/blog","state":"pending","status":"pending"}`
	type page map[string]string // part of the address → answer; "" = refused
	for _, c := range []struct {
		name, kind string
		page       page
		want       string
	}{
		{"nothing", providerGHE, page{"/check-runs": `{"check_runs":[]}`, "/status": `{"statuses":[]}`}, core.TestsNone},
		{"only our own mark", providerGHE, page{"/check-runs": `{}`, "/status": `{"statuses":[` + mark + `]}`}, core.TestsNone},
		{"running", providerGHE, page{"/check-runs": `{"check_runs":[{"status":"completed","conclusion":"success"},{"status":"in_progress","conclusion":null}]}`, "/status": `{}`}, core.TestsRunning},
		{"done", providerGHE, page{"/check-runs": `{"check_runs":[{"status":"completed","conclusion":"success"},{"status":"completed","conclusion":"skipped"}]}`, "/status": `{"statuses":[` + mark + `]}`}, core.TestsGood},
		{"one failed", providerGHE, page{"/check-runs": `{"check_runs":[{"status":"completed","conclusion":"failure"},{"status":"queued"}]}`, "/status": `{}`}, core.TestsBad},
		{"an older kind", providerGHE, page{"/check-runs": `{}`, "/status": `{"statuses":[{"context":"ci/build","state":"pending"}]}`}, core.TestsRunning},
		{"gitlab", providerGitLab, page{"/pipelines": `[{"status":"running","source":"external"},{"status":"success","source":"push"},{"status":"failed","source":"push"}]`}, core.TestsGood},
		{"gitlab waits for a hand", providerGitLab, page{"/pipelines": `[{"status":"manual","source":"push"}]`}, core.TestsRunning},
		{"gitlab without", providerGitLab, page{"/pipelines": `[{"status":"pending","source":"external"}]`}, core.TestsNone},
		{"gitea", providerGitea, page{"/statuses": `[` + mark + `,{"context":"test","status":"success"},{"context":"test","status":"pending"}]`}, core.TestsGood},
		{"gitea failed", providerGitea, page{"/statuses": `[{"context":"a","status":"success"},{"context":"b","status":"failure"}]`}, core.TestsBad},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newBench(t)
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				for part, answer := range c.page {
					if strings.HasSuffix(r.URL.Path, part) {
						_, _ = io.WriteString(w, answer)
						return
					}
				}
				t.Errorf("asked for %s", r.URL)
				w.WriteHeader(404)
			}))
			defer srv.Close()
			b.s.git = newGitHost(srv.Client().Transport, true, nil)
			b.exec(`INSERT INTO git_accounts (id, provider, base_url, name, login, token_enc, created_at) VALUES ('git_x',?,?,'Ada','ada',?,1)`, c.kind, srv.URL, b.db.Box.Seal(tokenScope("git_x"), "tok"))
			b.exec(`INSERT INTO repos (id, account_id, provider, full_name, clone_url, default_branch, remote_id, created_at) VALUES ('repo_x','git_x',?,'acme/blog',?,'main','7',1)`, c.kind, srv.URL+"/acme/blog.git")
			if got, err := b.s.TestsOf(t.Context(), "repo_x", shaA); err != nil || got != c.want {
				t.Errorf("%q, %v; want %q", got, err, c.want)
			}
		})
	}
}

// A fine-grained token cannot get the right for checks, so its Actions are read instead.
func TestTestsWithATokenForActions(t *testing.T) {
	b := newBench(t)
	repo, allowed := b.connect(), true
	b.gh.set(func() {
		b.gh.override = func(w http.ResponseWriter, r *http.Request) bool {
			switch {
			case strings.HasSuffix(r.URL.Path, "/actions/runs") && allowed:
				_, _ = io.WriteString(w, `{"workflow_runs":[{"status":"completed","conclusion":"success"}]}`)
			case strings.HasSuffix(r.URL.Path, "/check-runs"), strings.HasSuffix(r.URL.Path, "/status"), strings.HasSuffix(r.URL.Path, "/actions/runs"):
				w.WriteHeader(403)
				_, _ = io.WriteString(w, `{"message":"Resource not accessible by personal access token"}`)
			default:
				return false
			}
			return true
		}
	})
	if got, err := b.s.TestsOf(t.Context(), repo, shaA); err != nil || got != core.TestsGood {
		t.Errorf("%q, %v", got, err)
	}
	b.gh.set(func() { allowed = false })
	if err := b.s.CheckTests(t.Context(), repo); err == nil || !strings.Contains(asText(err).EN, "Actions") {
		t.Errorf("%v", err)
	}
}
