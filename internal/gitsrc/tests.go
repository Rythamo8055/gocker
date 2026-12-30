package gitsrc

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/boracomet/gocker/internal/core"
)

// An app can wait with a new version until the tests of its commit are done. Nothing has to be set up for that on the
// Git server: Gocker reads there what everybody sees beside the commit.

var (
	errNoTests = core.Conflict("no_commit_tests", core.T(
		"Gocker can only see the tests of a repository that comes from a connected account on GitHub, GitLab or Gitea. Connect the account under Code and add the repository from there.",
		"Gocker yalnızca bağlı bir GitHub, GitLab ya da Gitea hesabından eklenen depoların testlerini görebilir. Hesabı Kodlar sayfasında bağlayıp depoyu oradan ekleyin."))
	errTestsRight = core.Conflict("github_checks_right", core.T(
		"This connection to GitHub may not see the tests. It needs one more permission, “Checks: Read-only”. Allow it on GitHub under the settings of the app, then turn this on again.",
		"Bu GitHub bağlantısı testleri göremiyor. Bir izin daha gerekiyor: “Checks: Read-only”. Bunu GitHub'da uygulamanın ayarlarından verin, sonra burayı yeniden açın."))
)

// ownMarks begins the names under which Gocker itself tells about versions. They are no tests.
const ownMarks = "gocker/"

// CheckTests implements core.TestReader.
func (s *Service) CheckTests(ctx context.Context, repoID string) error {
	r, err := s.repo(ctx, repoID)
	if err != nil {
		return err
	}
	_, err = s.TestsOf(ctx, repoID, r.DefaultBranch)
	return err
}

// TestsOf implements core.TestReader.
func (s *Service) TestsOf(ctx context.Context, repoID, commit string) (string, error) {
	r, err := s.repo(ctx, repoID)
	if err != nil {
		return "", err
	}
	if !canMark(r) {
		return "", errNoTests
	}
	src, err := s.source(ctx, r.AccountID)
	if err != nil {
		return "", err
	}
	get := func(path string, need need, out any) error {
		if src.provider == providerGitHub {
			_, _, err := s.gh.do(ctx, call{path: path, token: src.token, need: need, out: out})
			return err
		}
		_, err := s.ask(ctx, src, http.MethodGet, path, nil, out)
		return err
	}
	at := "/repos/" + escaped(r.FullName) + "/commits/" + url.PathEscape(commit)
	switch src.provider {
	case providerGitLab:
		var list []struct{ Status, Source string }
		if err := get("/projects/"+url.PathEscape(r.remoteID)+"/pipelines?per_page=20&sha="+url.QueryEscape(commit), 0, &list); err != nil {
			return "", err
		}
		for _, p := range list { // the newest first
			if p.Source != "external" { // that one is made of the marks of others, ours among them
				return testWord(p.Status), nil
			}
		}
		return core.TestsNone, nil
	case providerGitea:
		var list []gitMark
		if err := get(at+"/statuses?sort=recentupdate&limit=50", 0, &list); err != nil {
			return "", err
		}
		return marksSay(list), nil
	}

	// GitHub keeps what its own machines and most others say as checks, and the word of older ones as statuses.
	var checks struct {
		Runs []struct{ Status, Conclusion string } `json:"check_runs"`
		Work []struct{ Status, Conclusion string } `json:"workflow_runs"`
	}
	err = get(at+"/check-runs?per_page=100", needChecks, &checks)
	if st := apiStatus(err); st == http.StatusForbidden || st == http.StatusNotFound {
		if isAppToken(src.token) {
			s.dropToken(r.AccountID) // the next one has the right, when somebody gives it now
			return "", errTestsRight.With(err)
		}
		if commit == r.DefaultBranch { // there is no right for checks among those of a fine-grained token, only this one
			err = get("/repos/"+escaped(r.FullName)+"/actions/runs?per_page=1", needChecks, &checks)
		} else {
			err = get("/repos/"+escaped(r.FullName)+"/actions/runs?per_page=100&head_sha="+url.QueryEscape(commit), needChecks, &checks)
		}
	}
	if err != nil {
		return "", err
	}
	all := []string{}
	for _, c := range append(checks.Runs, checks.Work...) {
		if c.Status == "completed" {
			c.Status = c.Conclusion
		}
		all = append(all, testWord(c.Status))
	}
	var marks struct{ Statuses []gitMark }
	if err := get(at+"/status?per_page=100", needStatuses, &marks); err == nil {
		all = append(all, marksSay(marks.Statuses))
	} else if st := apiStatus(err); st != http.StatusForbidden && st != http.StatusNotFound {
		return "", err
	}
	return together(all), nil
}

// gitMark is what somebody said about a commit. GitHub calls the word a state and Gitea a status.
type gitMark struct{ Context, State, Status string }

// marksSay takes the first word of each, which is the newest.
func marksSay(list []gitMark) string {
	seen, all := map[string]bool{}, []string{}
	for _, m := range list {
		if seen[m.Context] || strings.HasPrefix(m.Context, ownMarks) {
			continue
		}
		seen[m.Context] = true
		all = append(all, testWord(m.State+m.Status))
	}
	return together(all)
}

// testWord brings the words of all servers into ours. What is not known counts as not done yet.
func testWord(w string) string {
	switch w {
	case "success", "neutral", "skipped", "warning":
		return core.TestsGood
	case "failure", "failed", "error", "cancelled", "canceled", "timed_out", "action_required", "stale", "startup_failure":
		return core.TestsBad
	}
	return core.TestsRunning
}

func together(all []string) string {
	out := core.TestsNone
	for _, w := range all {
		switch {
		case w == core.TestsBad:
			return w
		case w == core.TestsRunning || w == core.TestsGood && out == core.TestsNone:
			out = w
		}
	}
	return out
}
