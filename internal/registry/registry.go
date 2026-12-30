// Package registry keeps the sign-ins for places that hand out private images.
package registry

import (
	"context"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/lazyre"
	"github.com/boracomet/gocker/internal/runtime"
	"github.com/boracomet/gocker/internal/store"
)

// Hub is how the sign-in for Docker Hub is stored.
const Hub = "docker.io"

// Service implements httpx.Module.
type Service struct{ o Options }

// Options is what New needs.
type Options struct {
	Store   *store.Store
	Audit   core.Auditor
	Confirm gin.HandlerFunc
	Try     func(ctx context.Context, l runtime.Login) error // asks the registry whether a sign-in is right
}

func New(o Options) *Service { return &Service{o} }

func (s *Service) Routes(_, api *gin.RouterGroup) {
	g := api.Group("/registries", httpx.Need(core.CapSettings))
	g.GET("", s.list)
	g.PUT("", s.o.Confirm, s.put)
	g.DELETE("/:id", s.o.Confirm, s.delete)
}

type entry struct {
	ID        string `json:"id"`
	Host      string `json:"host"` // with a path behind it when it is only for the images there, such as ghcr.io/my-company
	Username  string `json:"username"`
	CreatedAt int64  `json:"createdAt"`
	secret    string
}

func (s *Service) all(ctx context.Context) ([]entry, error) {
	rows, err := s.o.Store.DB.QueryContext(ctx, `SELECT id, host, username, secret_enc, created_at FROM registries ORDER BY host`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []entry{}
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.ID, &e.Host, &e.Username, &e.secret, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func login(place, user, password string) runtime.Login {
	host, path, _ := strings.Cut(place, "/")
	return runtime.Login{Host: host, Path: path, Username: user, Password: password}
}

func scope(host string) string { return "registry:" + host }

// Logins returns every sign-in that can be read, for the driver.
func (s *Service) Logins(ctx context.Context) []runtime.Login {
	all, err := s.all(ctx)
	if err != nil {
		slog.Error("registries not read", "err", err)
		return nil
	}
	var out []runtime.Login
	for _, e := range all {
		pass, err := s.o.Store.Box.Open(scope(e.Host), e.secret)
		if err != nil {
			slog.Error("the password of a registry cannot be read", "registry", e.Host, "err", err)
			continue
		}
		out = append(out, login(e.Host, e.Username, pass))
	}
	return out
}

func (s *Service) list(c *gin.Context) {
	all, err := s.all(c.Request.Context())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": all})
}

var (
	hostPattern = lazyre.New(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)
	pathPattern = lazyre.New(`^[a-z0-9]+([._-]+[a-z0-9]+)*(/[a-z0-9]+([._-]+[a-z0-9]+)*)*$`)
)

// cleanHost turns what people paste into what stands at the beginning of an image: a registry, or one part of it.
func cleanHost(in string) (string, bool) {
	h := strings.ToLower(strings.TrimSpace(in))
	h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
	h, path, _ := strings.Cut(h, "/")
	if path = strings.Trim(path, "/"); path == "v1" || path == "v2" { // where its programs talk to it
		path = ""
	}
	if path != "" {
		if len(path) > 200 || !pathPattern.MatchString(path) {
			return "", false
		}
		path = "/" + path
	}
	switch h {
	case Hub:
		return Hub + path, true
	case "", "hub.docker.com", "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com":
		return Hub, in != ""
	}
	name, port := h, ""
	if n, p, err := net.SplitHostPort(h); err == nil {
		name, port = n, ":"+p
	}
	// The first part of an image is only a host when it has a dot or a port.
	if !hostPattern.MatchString(name) || !strings.Contains(name, ".") && port == "" && name != "localhost" || strings.Trim(port, ":0123456789") != "" {
		return "", false
	}
	return name + port + path, true
}

// taken returns an error when there is a sign-in for host already: its password could not be brought back.
func (s *Service) taken(ctx context.Context, host string) error {
	all, err := s.all(ctx)
	if err != nil {
		return err
	}
	for _, e := range all {
		if e.Host != host {
			continue
		}
		return core.Conflict("registry_exists", core.Tf(
			"There is already a sign-in for {0}, with the user name {1}. If you replace it, its password is gone. To keep both, write behind the address what the new one is for, for example {2}.",
			"{0} için zaten bir giriş var, kullanıcı adı {1}. Değiştirirseniz onun parolası gider. İkisini de tutmak için adresin arkasına yenisinin ne için olduğunu yazın, örneğin {2}.",
			host, e.Username, host+"/my-company"))
	}
	return nil
}

func (s *Service) put(c *gin.Context) {
	var in struct {
		Host     string `json:"host"`
		Username string `json:"username"`
		Password string `json:"password"`
		Replace  bool   `json:"replace"` // the sign-in that is there for the same address
	}
	if !httpx.Bind(c, &in) {
		return
	}
	host, ok := cleanHost(in.Host)
	in.Username = strings.TrimSpace(in.Username)
	switch {
	case !ok:
		httpx.Fail(c, core.Bad("host", "bad_host", core.T("Type the address of the registry, for example ghcr.io or ghcr.io/my-company.", "Deponun adresini yazın, örneğin ghcr.io ya da ghcr.io/sirketim.")))
		return
	case in.Username == "" || len(in.Username) > 200:
		httpx.Fail(c, core.Bad("username", "missing_username", core.T("Type the user name.", "Kullanıcı adını yazın.")))
		return
	case in.Password == "" || len(in.Password) > 16<<10: // a key file of Google is long
		httpx.Fail(c, core.Bad("password", "missing_password", core.T("Type the password or access token.", "Parolayı ya da erişim anahtarını yazın.")))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
	defer cancel()
	if !in.Replace {
		if err := s.taken(ctx, host); err != nil {
			httpx.Fail(c, err)
			return
		}
	}
	if err := s.o.Try(ctx, login(host, in.Username, in.Password)); err != nil {
		httpx.Fail(c, err)
		return
	}
	then := `DO NOTHING`
	if in.Replace {
		then = `DO UPDATE SET username=excluded.username, secret_enc=excluded.secret_enc`
	}
	res, err := s.o.Store.DB.ExecContext(ctx, `INSERT INTO registries (id, host, username, secret_enc, created_at) VALUES (?,?,?,?,?)
		ON CONFLICT (host) `+then, core.NewID("reg"), host, in.Username, s.o.Store.Box.Seal(scope(host), in.Password), core.Now())
	if err == nil {
		var n int64
		if n, err = res.RowsAffected(); err == nil && n == 0 { // somebody else was faster
			err = s.taken(ctx, host)
		}
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.o.Audit.Record(ctx, httpx.User(c), "registry.save", "settings", "registries", map[string]any{"host": host, "username": in.Username})
	httpx.OK(c, nil)
}

func (s *Service) delete(c *gin.Context) {
	ctx := c.Request.Context()
	var host string
	err := s.o.Store.DB.QueryRowContext(ctx, `SELECT host FROM registries WHERE id=?`, c.Param("id")).Scan(&host)
	if err == nil {
		_, err = s.o.Store.DB.ExecContext(ctx, `DELETE FROM registries WHERE id=?`, c.Param("id"))
	}
	if err != nil {
		httpx.Fail(c, store.NotFound(err))
		return
	}
	s.o.Audit.Record(ctx, httpx.User(c), "registry.delete", "settings", "registries", map[string]any{"host": host})
	httpx.OK(c, nil)
}
