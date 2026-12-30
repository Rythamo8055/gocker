package main

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// open are the addresses that answer without an account: the way in, and what brings its own key.
var open = []string{
	"GET /setup", "POST /setup", "GET /setup/move", "POST /setup/move", "POST /setup/move/open", "POST /setup/standby", "POST /setup/lost", "POST /setup/lost/host", "POST /setup/lost/look",
	"POST /auth/password-check", "POST /auth/login", "POST /auth/login/2fa", "POST /auth/passkey/start", "POST /auth/passkey", "POST /auth/forgot", "POST /auth/reset",
	"GET /auth/invite/:token", "POST /auth/invite/:token", "GET /auth/oidc", "POST /auth/oidc/start", "GET /auth/oidc/callback", "POST /auth/oidc/finish",
	"POST /mcp", "POST /standby/news", "POST /standby/end",
}

// harmless are the addresses that also answer people who may see nothing: lists that are empty for them, and what is the
// same for everybody.
var harmless = []string{
	"GET /apps", "GET /scans", "GET /repos", "GET /projects", "GET /deployments", "GET /logs/search", "GET /events",
	"GET /catalog", "GET /drivers",
	"GET /terminal/ws",         // opens nothing without a ticket, and a ticket is asked for as above
	"GET /uploads/:id/inspect", // only what the same person has sent
}

// bodies are for the handlers that look at what was sent before they ask who sent it.
var bodies = map[string]string{
	"POST /apps/:id/files/folders": `{"name":"x"}`,
	"PUT /projects/:id/env":        `{"items":[]}`,
	"PUT /environments/:id/env":    `{"items":[]}`,
	"PUT /projects/:id/apart":      `{"apart":false}`,
}

// TestEveryAddressIsGuarded asks every address of the panel as somebody without an account, and as somebody whose role
// allows nothing. A new address that forgets to ask who is there fails here, and so does one that answers people who may
// see nothing without anybody having thought about it.
func TestEveryAddressIsGuarded(t *testing.T) {
	var routes gin.RoutesInfo
	routesReady = func(r gin.RoutesInfo) { routes = r }
	defer func() { routesReady = nil }()
	cfg, owner := startGocker(t)
	owner.call("POST", "/auth/confirm", m{"password": e2ePassword}, nil, 200)

	var project struct {
		Item struct {
			ID           string
			Environments []struct{ ID string }
		}
	}
	owner.call("POST", "/projects", m{"name": "Hidden", "environments": []string{"Live"}}, &project, 200)
	room := project.Item.Environments[0].ID
	var a struct {
		Item       struct{ ID string }
		Deployment struct{ ID string }
	}
	owner.call("POST", "/apps", m{"name": "Secret", "source": "image", "driver": "docker", "image": "nginx:alpine", "port": 80, "web": true, "environmentId": room}, &a, 200)
	var role struct{ Item struct{ ID string } }
	owner.call("POST", "/roles", m{"name": "Nothing", "caps": []string{}, "grants": []m{}}, &role, 200)
	var invite struct{ Link string }
	owner.call("POST", "/invites", m{"email": "stranger@example.com", "roleId": role.Item.ID}, &invite, 200)
	stranger, nobody := newBrowser(t, cfg.PanelAddr), newBrowser(t, cfg.PanelAddr)
	stranger.call("POST", "/auth/invite/"+invite.Link[strings.LastIndex(invite.Link, "/")+1:], m{"name": "Stranger", "password": e2ePassword + "!", "locale": "en"}, nil, 200)
	stranger.call("POST", "/auth/confirm", m{"password": e2ePassword + "!"}, nil, 200) // otherwise that question hides a missing check

	fill := func(path string) string {
		parts := strings.Split(path, "/")
		for i, p := range parts {
			if !strings.HasPrefix(p, ":") && !strings.HasPrefix(p, "*") {
				continue
			}
			parts[i] = "x"
			if p == ":id" && i > 0 {
				switch parts[i-1] {
				case "apps":
					parts[i] = a.Item.ID
				case "deployments":
					parts[i] = a.Deployment.ID
				case "projects":
					parts[i] = project.Item.ID
				case "environments":
					parts[i] = room
				}
			}
		}
		return strings.Join(parts, "/")
	}
	ask := func(b *browser, method, pattern string) (int, string, string) {
		path, body := fill(strings.TrimPrefix(pattern, method+" ")), ""
		if method != "GET" {
			body = "{}"
		}
		if b, ok := bodies[pattern]; ok {
			body = b
		}
		req, _ := http.NewRequest(method, b.base+path+"?q=nothing&path=/data/x", strings.NewReader(body))
		req.Header.Set("X-Gocker", "1")
		res, err := b.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
			return res.StatusCode, "", "(a stream)"
		}
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4000))
		var e struct{ Error struct{ Code string } }
		_ = json.Unmarshal(raw, &e)
		return res.StatusCode, e.Error.Code, string(raw)
	}

	n := 0
	for _, r := range routes {
		path, ok := strings.CutPrefix(r.Path, "/api/v1")
		if !ok || slices.Contains(open, r.Method+" "+path) || strings.HasPrefix(path, "/scim/") {
			continue
		}
		n++
		name := r.Method + " " + path
		if code, why, _ := ask(nobody, r.Method, name); code != 401 {
			t.Errorf("%s answers somebody without an account: %d %s", name, code, why)
		}
		if strings.HasPrefix(path, "/me") || strings.HasPrefix(path, "/auth/") { // their own account
			continue
		}
		code, why, body := ask(stranger, r.Method, name)
		refused := code == 403 && why != "confirm_required" || code == 404
		switch {
		case refused:
		case !slices.Contains(harmless, name):
			t.Errorf("%s answers somebody who may see nothing: %d %.300s", name, code, body)
		case strings.Contains(body, "Secret") || strings.Contains(body, "Hidden") || strings.Contains(body, a.Item.ID):
			t.Errorf("%s tells somebody who may see nothing about an app: %.300s", name, body)
		}
	}
	if n < 200 {
		t.Errorf("only %d addresses were asked", n)
	}
}
