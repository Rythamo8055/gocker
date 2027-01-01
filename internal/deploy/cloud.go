package deploy

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
)

// Names behind Cloudflare (orange cloud): visitors see its addresses instead of ours. Until a name has its certificate
// they would only see an error of Cloudflare, so the cloud comes after that. It never gets in the way of the next
// certificate: whoever can switch the cloud can also prove the name with a DNS record.

var (
	errCloudSecure = core.Conflict("cloud_needs_https", core.T(
		"This only works for a secure name (https). Names that come through the permanent tunnel are behind Cloudflare anyway.",
		"Bu yalnızca güvenli bağlantılı (https) adlarda çalışır. Kalıcı tünelden gelen adlar zaten Cloudflare'in arkasındadır."))
	errCloudDeep = core.Conflict("cloud_deep", core.T(
		"Cloudflare's free certificate only covers names with one part before the domain, such as blog.example.com, not a.blog.example.com. Without a certificate for this name at Cloudflare (Advanced Certificate Manager), browsers would show an error.",
		"Cloudflare'in ücretsiz sertifikası yalnızca alan adının önünde tek bölüm olan adları kapsar: blog.example.com olur, a.blog.example.com olmaz. Cloudflare'de bu ad için ayrı bir sertifikanız (Advanced Certificate Manager) yoksa tarayıcılar hata gösterir."))

	textNoCloud = core.T("This name works, but it could not be put behind Cloudflare.", "Bu ad çalışıyor ama Cloudflare'in arkasına alınamadı.")
)

// mayCloud tells why somebody cannot put a name behind Cloudflare.
func (s *Service) mayCloud(p *core.Principal, d core.Domain) error {
	if !d.HTTPS || d.Via == core.ViaTunnel {
		return errCloudSecure
	}
	if s.o.Names == nil {
		return errNoNames
	}
	switch zone := core.DomainOf(d.Host, s.o.Names.Zones()); {
	case zone == "":
		return core.ErrNoDomain
	case len(s.tunnels([]string{zone})) == 0:
		return core.ErrNoCloud
	case !slices.Contains(s.zones(p), zone), d.Via == "" && !p.Can(core.CapSettings): // that record somebody made by hand
		return errNotShared
	}
	return nil
}

// deep tells whether the certificate that Cloudflare shows to visitors leaves a name out.
func (s *Service) deep(host string) bool {
	zone := core.DomainOf(host, s.o.Names.Zones())
	return len(s.tunnels([]string{zone})) > 0 && strings.Count(host, ".")-strings.Count(zone, ".") > 1 // for others mayCloud says why not
}

// lockReady tells whether Cloudflare would find a certificate here.
func (s *Service) lockReady(app core.App, d core.Domain) bool {
	return d.HTTPS && d.Status == domainActive && (s.proxyStatus().secure() || s.straight(app, d))
}

// cloud puts a name behind Cloudflare that shall be there, as soon as it can be.
func (s *Service) cloud(ctx context.Context, app core.App, d core.Domain) error {
	if !d.Cloud || s.o.Names == nil || !s.lockReady(app, d) {
		return nil
	}
	s.clouding.Lock()
	defer s.clouding.Unlock()
	if now, used, err := s.user(ctx, d.Host); err != nil || !used || !now.Cloud { // somebody may have changed his mind
		return err
	}
	return s.o.Names.Cloud(ctx, d.Host, true)
}

// turnCloud does what somebody wishes and keeps it. Nothing is kept that Cloudflare refused.
func (s *Service) turnCloud(ctx context.Context, app core.App, d core.Domain, away bool) error {
	if d.Cloud && d.Via != "" { // the record may be gone
		if err := s.lead(ctx, app, d, false); err != nil {
			return err
		}
	}
	s.clouding.Lock()
	defer s.clouding.Unlock()
	if !away && (!d.Cloud || s.lockReady(app, d)) {
		if err := s.o.Names.Cloud(ctx, d.Host, d.Cloud); err != nil && (d.Cloud || !isCode(err, "no_record")) { // without a record there is nothing to take away
			return err
		}
	}
	return s.st.SetCloud(ctx, app.ID, d.ID, d.Cloud)
}

// cloudSoon is called when something about a name has changed: it may have got its certificate.
func (s *Service) cloudSoon(app core.App, host string) {
	d, used, err := s.user(s.base, host)
	if err != nil || !used || !d.Cloud || !s.lockReady(app, d) {
		return
	}
	if _, err := s.st.DB.ExecContext(s.base, `INSERT INTO names_due (host) VALUES (?) `+dueAgain, host); err != nil {
		slog.Error("a name does not get behind Cloudflare", "host", host, "err", err)
		return
	}
	s.spawn(s.leadDue)
}

// setCloud switches it on or off.
func (s *Service) setCloud(c *gin.Context) {
	app, p, ok := s.app(c, core.LevelManage)
	if !ok {
		return
	}
	var b struct {
		On   bool `json:"on"`
		Sure bool `json:"sure"`
	}
	if !httpx.Bind(c, &b) {
		return
	}
	ctx := c.Request.Context()
	d, err := s.domain(ctx, app, c.Param("domainId"))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	err = s.mayCloud(p, d)
	away := !b.On && (isCode(err, core.ErrNoDomain.Code) || isCode(err, errNoNames.Code)) // the account is gone, so only the wish can go
	if err == nil && b.On && !b.Sure && s.deep(d.Host) {
		err = errCloudDeep
	}
	if d.Cloud = b.On; err == nil || away {
		err = s.turnCloud(ctx, app, d, away)
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.o.Audit.Record(ctx, p, "domain.cloud", "app", app.ID, map[string]any{"name": app.Name, "host": d.Host, "on": b.On})
	s.cloudSoon(app, d.Host) // the certificate may have come in the meantime
	httpx.OK(c, gin.H{"item": domainFor(p, d)})
}
