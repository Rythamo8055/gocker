package deploy

import (
	"context"
	"crypto/tls"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
)

// Names with a star whose visitors go straight to the server of their app. Names without one do that by themselves. With
// a star somebody has to say so: the DNS record may lead to this machine, and the certificate has to be one that people
// brought along, because a server cannot get one for a star.

var (
	errNoStar = core.Bad("straight", "no_star", core.T(
		"Only a name with a star needs this. Visitors of all other names go straight to a server that receives them itself.",
		"Bu yalnızca yıldızlı adlar için gerekir. Diğer adların ziyaretçileri, onları kendisi karşılayan bir sunucuya zaten doğrudan gider."))
	errStraightSecure = core.Conflict("straight_needs_https", core.T(
		"This only works for a secure name (https) that does not come through the permanent tunnel.",
		"Bu yalnızca kalıcı tünelden geçmeyen, güvenli bağlantılı (https) adlarda çalışır."))
	errStraightServer = core.Conflict("straight_needs_server", core.T(
		"The app has to run on one other server only, and that server has to receive its visitors itself. You switch that on at the server, on the page Servers.",
		"Uygulama yalnızca tek bir başka sunucuda çalışmalı ve o sunucu ziyaretçilerini kendisi karşılamalı. Bunu Sunucular sayfasında, o sunucuda açarsınız."))
	errStraightCertificate = core.Conflict("straight_needs_certificate", core.T(
		"A server cannot get a certificate for a name with a star by itself. First add one of your own that covers this name, under Settings → Panel.",
		"Bir sunucu yıldızlı bir ad için kendi başına sertifika alamaz. Önce bu adı kapsayan kendi sertifikanızı Ayarlar → Panel altında ekleyin."))

	textStarEnded = core.T(
		"The certificate you brought along for this name has ended or ends soon. The server cannot get one for a star by itself, so add the new one under Settings → Panel.",
		"Bu ad için getirdiğiniz sertifikanın süresi doldu ya da yakında doluyor. Sunucu yıldızlı bir ad için kendi başına sertifika alamaz; yenisini Ayarlar → Panel altında ekleyin.")
	textStillHere = core.T(
		"The server is ready, but this name still leads to the panel's machine, where nobody answers for it any more. Change the DNS record now.",
		"Sunucu hazır, ama bu ad hâlâ panelin makinesine götürüyor ve orada artık yanıt veren yok. DNS kaydını şimdi değiştirin.")
	textBehindProxy = core.T(
		"The server is ready. The name leads to a service in between, such as Cloudflare, so whether it sends visitors on to the server could not be checked.",
		"Sunucu hazır. Ad, Cloudflare gibi aradaki bir hizmete götürüyor; ziyaretçileri sunucuya iletip iletmediği kontrol edilemedi.")
	textServerSilent = core.T(
		"The server does not answer for this name with your certificate yet. Check that its port 443 is open, then check again.",
		"Sunucu bu ad için sertifikanızla henüz yanıt vermiyor. 443 portunun açık olduğuna bakıp yeniden deneyin.")
)

// sample is a name that can be looked up and opened: nobody can do that with a star.
func sample(host string) string {
	if rest, star := strings.CutPrefix(host, "*."); star {
		return "gocker-check." + rest
	}
	return host
}

// mayGoStraight tells why the visitors of a name with a star cannot go straight to the server of the app.
func (s *Service) mayGoStraight(app core.App, d core.Domain) error {
	own := s.kept(d.Host)
	switch {
	case !core.IsStar(d.Host):
		return errNoStar
	case !d.HTTPS || d.Via == core.ViaTunnel:
		return errStraightSecure
	case !s.direct(app):
		return errStraightServer
	case own == nil || own.Leaf != nil && !s.now().Before(own.Leaf.NotAfter):
		return errStraightCertificate
	}
	return nil
}

// canGoStraight is for the page: the switch is only shown where it would work, and where it is on.
func (s *Service) canGoStraight(app core.App, d core.Domain) bool {
	return d.Path == "" && core.IsStar(d.Host) && (d.Straight || s.mayGoStraight(app, d) == nil)
}

// straightPlan is what people should know before the way of a name changes.
type straightPlan struct {
	Done bool        `json:"done"`
	DNS  *dnsResult  `json:"dns"`  // where the star has to lead, null when Gocker sees to it or it leads there
	Lost []string    `json:"lost"` // names of other apps that live on its record, and would lead to the wrong machine
	News string      `json:"news"` // the name for new apps, when it lives on that record too
	Item core.Domain `json:"item"`
}

// setStraight switches it on or off. Without sure it only does so when there is nothing to know before.
func (s *Service) setStraight(c *gin.Context) {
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
	if err == nil && b.On {
		err = s.mayGoStraight(app, d)
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if d.Straight == b.On {
		httpx.OK(c, straightPlan{Done: true, Lost: []string{}, Item: domainFor(p, d)})
		return
	}
	d.Straight = b.On
	plan := straightPlan{Lost: []string{}, Item: domainFor(p, d)}
	if !b.Sure {
		if plan, err = s.planStraight(ctx, p, app, d); err != nil {
			httpx.Fail(c, err)
			return
		}
		if plan.DNS != nil || len(plan.Lost) > 0 || plan.News != "" {
			httpx.OK(c, plan)
			return
		}
	}
	if err := s.st.SetStraight(ctx, app.ID, d.ID, b.On); err != nil {
		httpx.Fail(c, err)
		return
	}
	s.o.Audit.Record(ctx, p, "domain.straight", "app", app.ID, map[string]any{"name": app.Name, "host": d.Host, "on": b.On})
	s.applyRoutes(ctx)
	now := d // the checks below go on with d while this is sent
	now.Status, now.LastError = domainPending, ""
	plan.Done, plan.Item = true, domainFor(p, now)
	if d.Via != "" {
		s.leadAgain(app)
	}
	s.spawn(func() {
		ctx, cancel := context.WithTimeout(s.base, 20*time.Second)
		s.noteDNS(ctx, app, d.ID, s.checkDNSOf(ctx, app, d))
		cancel()
		if s.awaitLock(app, d); !b.On {
			s.awaitShared(app, d)
		}
	})
	httpx.OK(c, plan)
}

// planStraight looks at what a change of the way of d would mean. d says how it shall be.
func (s *Service) planStraight(ctx context.Context, p *core.Principal, app core.App, d core.Domain) (straightPlan, error) {
	plan := straightPlan{Lost: []string{}, Item: domainFor(p, d)}
	if d.Via != "" { // the record is ours: it follows, and every name of ours has one of its own
		return plan, nil
	}
	now := s.checkDNSOf(ctx, app, d)
	if !now.OK {
		plan.DNS = &now
	}
	// Whoever has no record of its own lives on that of the star.
	all, err := s.st.Domains(ctx, "")
	if err != nil {
		return plan, err
	}
	rest := strings.TrimPrefix(d.Host, "*.")
	star := addresses(first(s.o.LookupHost(ctx, sample(d.Host))))
	for _, o := range all {
		if o.ID == d.ID || o.Via != "" || core.StarOf(o.Host) != d.Host {
			continue
		}
		its, err := s.st.App(ctx, o.AppID)
		if err != nil {
			continue
		}
		if s.straight(its, o) == d.Straight && (!d.Straight || its.ServerID == app.ServerID) { // it goes where the star will lead
			continue
		}
		if own := addresses(first(s.o.LookupHost(ctx, o.Host))); len(star) == 0 || len(own) == 0 || !slices.Equal(sorted(own), sorted(star)) {
			continue
		}
		name := o.Host
		if p.LevelOn(its) >= core.LevelView {
			name += " (" + its.Name + ")"
		}
		plan.Lost = append(plan.Lost, name)
	}
	b, err := s.baseName(ctx)
	if err != nil {
		return plan, err
	}
	if d.Straight && b.Host == rest && b.Via == "" {
		plan.News = b.Host
	}
	return plan, nil
}

func first(ips []string, _ error) []string { return ips }

func sorted(v []string) []string { return slices.Sorted(slices.Values(v)) }

// awaitStar watches a star whose visitors arrive on a server. It asks that server itself: whoever opens the name could
// also land at a service in between, or still here.
func (s *Service) awaitStar(app core.App, d core.Domain) {
	there := false
	for _, wait := range []time.Duration{0, 5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute} {
		select {
		case <-time.After(wait):
		case <-s.base.Done():
			return
		}
		if now, err := s.domain(s.base, app, d.ID); err != nil || !now.Straight {
			return // changed since
		}
		if there = s.serverAnswers(s.base, app, d.Host); !there {
			continue
		}
		if status, why := s.starState(app, d); status == domainActive {
			s.setDomain(s.base, d.Host, status, why)
			return
		}
	}
	status, why := domainPending, textServerSilent
	if there {
		status, why = s.starState(app, d)
	}
	s.changeDomain(s.base, d.Host, func(string) (string, core.Text) { return status, why })
}

// starState says how a star is doing whose server is ready.
func (s *Service) starState(app core.App, d core.Domain) (string, core.Text) {
	ctx, cancel := context.WithTimeout(s.base, 15*time.Second)
	defer cancel()
	r := s.checkDNSOf(ctx, app, d)
	var here []string
	if s.o.PublicIPs != nil {
		here = addresses(s.o.PublicIPs(ctx))
	}
	switch {
	case r.OK:
		return domainActive, core.Text{}
	case slices.ContainsFunc(r.Found, func(ip string) bool { return slices.Contains(here, ip) }):
		return domainPending, textStillHere
	case len(r.Found) > 0 && !slices.ContainsFunc(r.Found, func(ip string) bool { return slices.Contains(r.Expected, ip) }):
		return domainActive, textBehindProxy
	}
	return domainPending, r.Message
}

// answersThere tells whether the server of an app shows the certificate people brought along for a name.
func (s *Service) answersThere(ctx context.Context, app core.App, host string) bool {
	own := s.kept(host)
	if own == nil {
		return false
	}
	for _, ip := range s.o.Fronts.Addresses(app.ServerID) {
		if showsOwn(ctx, ip, sample(host), own) {
			return true
		}
	}
	return false
}

// showsOwn opens an encrypted connection to an address and compares the certificate it shows.
func showsOwn(ctx context.Context, to, name string, own *tls.Certificate) bool {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	conn, err := (&tls.Dialer{Config: &tls.Config{ServerName: name, InsecureSkipVerify: true}}).DialContext(ctx, "tcp", net.JoinHostPort(to, "443")) // only compared
	if err != nil {
		return false
	}
	defer conn.Close()
	return conn.(*tls.Conn).ConnectionState().PeerCertificates[0].Equal(own.Leaf)
}

// NeedCertificate lists the names that go straight to a server with a certificate people brought along, among those that
// only this one covers. The server could not get another.
func (s *Service) NeedCertificate(ctx context.Context, covers func(host string) bool) ([]string, error) {
	all, err := s.st.Domains(ctx, "")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range all {
		if !d.Straight || !covers(d.Host) {
			continue
		}
		if app, err := s.st.App(ctx, d.AppID); err == nil && s.straight(app, d) {
			out = append(out, d.Host)
		}
	}
	return out, nil
}
