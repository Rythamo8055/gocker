package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
)

// An app can have an address that publishes it when somebody calls it: a pipeline whose tests are done, or a registry
// that got a new image. Whoever knows the address can do this one thing and nothing else, so it needs no account and no
// program. What it starts is a version like the ones that come by themselves: it waits for an approval and for the end
// of a quiet time, and it never starts an app that somebody stopped.

const (
	// HookPath is where the deploy addresses of the apps begin. The Git webhooks have the rest of /hooks/.
	HookPath = "/hooks/deploy/"

	hookCalls = 20 // of one app
	hookSpan  = 10 * time.Minute
)

var (
	errHookOften = &core.Error{Status: http.StatusTooManyRequests, Code: "too_many_requests", Message: core.T(
		"This address was called very often in the last minutes. Please try again later.",
		"Bu adres son dakikalarda çok sık çağrıldı. Lütfen daha sonra yeniden deneyin.")}
	errHookUpload = core.Conflict("hook_not_possible", core.T(
		"The code of this app is sent by hand, so there is nothing newer to get. Send it with: gocker deploy",
		"Bu uygulamanın kodu elle gönderiliyor, bu yüzden alınacak daha yeni bir şey yok. Şununla gönderin: gocker deploy"))
	errHookPreview = core.Conflict("hook_not_possible", core.T(
		"This is a preview. It follows its change request by itself.",
		"Bu bir önizleme. Değişiklik isteğini kendiliğinden izler."))
	errHookCommit = core.Conflict("no_commits", core.T(
		"This app does not come from a Git repository, so it has no commits. Call the address without one.",
		"Bu uygulama bir Git deposundan gelmiyor, bu yüzden commit'i yok. Adresi commit olmadan çağırın."))
)

// calls counts how often each deploy address was used, so that a leaked one cannot keep the machine busy without end.
type calls struct {
	mu sync.Mutex
	at map[string][]time.Time
}

func (c *calls) allow(appID string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	var recent []time.Time
	for _, t := range c.at[appID] {
		if d := now.Sub(t); d >= 0 && d < hookSpan {
			recent = append(recent, t)
		}
	}
	ok := len(recent) < hookCalls
	if ok {
		recent = append(recent, now)
	}
	if c.at == nil {
		c.at = map[string][]time.Time{}
	}
	c.at[appID] = recent
	return ok
}

// checkHook tells why an app cannot be published by an address.
func (s *Service) checkHook(app core.App) error {
	switch {
	case app.Preview.Of != "":
		return errHookPreview
	case app.Follows != "":
		return errIsProcess
	case app.Source == core.SourceUpload:
		return errHookUpload
	case app.Driver == core.DriverDocker && !app.HasCode():
		return checkSelfUpdate(app, s.isDatabase(app))
	}
	return nil
}

// HookHandler serves POST /hooks/deploy/<secret>. It must be reachable from the internet, so everybody who does not know
// an address gets the same answer.
func (s *Service) HookHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, body := http.StatusAccepted, gin.H{}
		d, err := s.receiveCall(r)
		if err != nil {
			var e *core.Error
			if !errors.As(err, &e) {
				slog.Error("deploy address failed", "err", err)
				e = core.Unavailable("busy", core.T("Gocker is busy right now. Please try again in a moment.", "Gocker şu anda meşgul. Lütfen birazdan yeniden deneyin."))
			}
			status, body = e.Status, gin.H{"error": gin.H{"code": e.Code, "message": e.Message}}
		} else {
			body["ok"], body["version"] = true, d.Number
			if d.Number == 0 {
				status = http.StatusOK // nothing was started, and the caller has no reason to try again
			}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	})
}

// receiveCall starts a version. What the caller sends in the body is only read when it is a list of events, see newInside.
// All others write something of their own there. A version with the number 0 means that there was nothing to do.
func (s *Service) receiveCall(r *http.Request) (*core.Deployment, error) {
	secret, ok := strings.CutPrefix(r.URL.Path, HookPath)
	if !ok || r.Method != http.MethodPost || secret == "" || len(secret) > 100 { // a GET could be the preview of a link
		return nil, core.ErrNotFound
	}
	ctx := r.Context()
	id, err := s.st.HookApp(ctx, hookHash(secret))
	if err != nil {
		return nil, err
	}
	app, err := s.st.App(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.checkHook(app); err != nil { // its settings may have changed since
		return nil, err
	}
	commit := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("commit")))
	switch {
	case commit == "":
	case app.Source != core.SourceGit:
		return nil, errHookCommit
	case !commitSHA.MatchString(commit):
		return nil, errBadCommit
	}
	if isEvents(r) && !newInside(r.Body, app) {
		return &core.Deployment{}, nil
	}
	if !s.called.allow(app.ID, s.now()) {
		return nil, errHookOften
	}
	d, err := s.Deploy(ctx, core.DeployRequest{AppID: app.ID, Trigger: core.TriggerHook, CommitSHA: commit})
	if err != nil {
		return nil, err
	}
	if err := s.st.HookUsed(context.WithoutCancel(ctx), app.ID); err != nil {
		slog.Warn("use of a deploy address not written down", "app", app.ID, "err", err)
	}
	return d, nil
}

// isEvents tells that the caller is the registry of the Distribution project, which many others are built on.
func isEvents(r *http.Request) bool {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && strings.HasPrefix(kind, "application/vnd.docker.distribution.events.")
}

// newInside looks for a new image of the app among the events of a registry. It reports every layer, every other image,
// and also when somebody fetches one, as we do for each version: without this look one version would call the next.
func newInside(body io.Reader, app core.App) bool {
	var in struct {
		Events []struct {
			Action string `json:"action"`
			Target struct {
				Repository string `json:"repository"`
				Tag        string `json:"tag"` // only a whole image has one
			} `json:"target"`
		} `json:"events"`
	}
	if json.NewDecoder(io.LimitReader(body, httpx.MaxBody)).Decode(&in) != nil {
		return false
	}
	name, _, _ := strings.Cut(app.Image, "@")
	tag := "latest"
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		name, tag = name[:i], name[i+1:]
	}
	for _, e := range in.Events {
		// An app that is built here may start from any image, so there every new one counts.
		if e.Action == "push" && e.Target.Tag != "" && (app.Source != core.SourceImage || e.Target.Tag == tag && strings.HasSuffix("/"+name, "/"+e.Target.Repository)) {
			return true
		}
	}
	return false
}

func hookHash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// hookView is what the panel shows about the deploy address of an app.
type hookView struct {
	On        bool       `json:"on"`
	CreatedAt int64      `json:"createdAt"`
	UsedAt    int64      `json:"usedAt"`  // 0 = never
	Public    bool       `json:"public"`  // the internet reaches this panel
	Problem   *core.Text `json:"problem"` // why this app cannot have one
}

func (s *Service) hookView(ctx context.Context, app core.App) (hookView, error) {
	v := hookView{Public: s.hookBase() != ""}
	h, err := s.st.Hook(ctx, app.ID)
	if err != nil {
		return v, err
	}
	if h != nil {
		v.On, v.CreatedAt, v.UsedAt = true, h.CreatedAt, h.UsedAt
	}
	var e *core.Error
	if errors.As(s.checkHook(app), &e) {
		v.Problem = &e.Message
	}
	return v, nil
}

func (s *Service) hookBase() string {
	if s.o.HookBase == nil {
		return ""
	}
	return strings.TrimRight(s.o.HookBase(), "/")
}

func (s *Service) getHook(c *gin.Context) {
	app, _, ok := s.app(c, core.LevelManage)
	if !ok {
		return
	}
	v, err := s.hookView(c.Request.Context(), app)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"item": v})
}

// createHook makes the address, or a new one in place of the old. Only this answer ever has it.
func (s *Service) createHook(c *gin.Context) {
	app, p, ok := s.app(c, core.LevelManage)
	if !ok {
		return
	}
	if err := s.checkHook(app); err != nil {
		httpx.Fail(c, err)
		return
	}
	ctx, secret := c.Request.Context(), core.NewSecret(32)
	if err := s.st.SetHook(ctx, app.ID, hookHash(secret), p.UserID); err != nil {
		httpx.Fail(c, err)
		return
	}
	s.o.Audit.Record(ctx, p, "app.hook.create", "app", app.ID, map[string]any{"name": app.Name})
	v, err := s.hookView(ctx, app)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	path := HookPath + secret
	url := ""
	if base := s.hookBase(); base != "" {
		url = base + path
	}
	httpx.OK(c, gin.H{"item": v, "path": path, "url": url})
}

func (s *Service) deleteHook(c *gin.Context) {
	app, p, ok := s.app(c, core.LevelManage)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	there, err := s.st.DropHook(ctx, app.ID)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if there {
		s.o.Audit.Record(ctx, p, "app.hook.delete", "app", app.ID, map[string]any{"name": app.Name})
	}
	httpx.OK(c, nil)
}
