package proxy

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

// An authority may say itself when a certificate should be renewed (RFC 9773). It does so above all when it has to take
// many of them back at once: then a new one is here before the old one stops working. Whatever goes wrong with this
// question, a certificate is renewed in the last third of its life all the same.

const (
	hintEvery = 6 * time.Hour  // between two questions about the same certificate, or longer when the authority says so
	hintMost  = 24 * time.Hour // but never longer than this
)

// hint asks the authority that is chosen now when the certificate should be renewed. A zero time means that it does not say.
func (i *issuer) hint(ctx context.Context, leaf *x509.Certificate) (at time.Time, wait time.Duration, err error) {
	id := hintID(leaf)
	if id == "" {
		return at, hintMost, nil
	}
	var now core.Authority
	if i.authority != nil {
		now = i.authority()
	}
	hc, directory := i.reach(now)
	var dir struct {
		RenewalInfo string `json:"renewalInfo"`
	}
	if _, err := askJSON(ctx, hc, directory, &dir); err != nil {
		return at, hintEvery, err
	}
	if dir.RenewalInfo == "" {
		return at, hintMost, nil
	}
	var info struct {
		SuggestedWindow struct{ Start, End time.Time } `json:"suggestedWindow"`
	}
	h, err := askJSON(ctx, hc, strings.TrimSuffix(dir.RenewalInfo, "/")+"/"+id, &info)
	if err != nil {
		return at, hintEvery, err // also when the certificate is from another authority, which this one does not know
	}
	wait = hintEvery
	if s, err := time.ParseDuration(h.Get("Retry-After") + "s"); err == nil {
		wait = min(max(s, hintEvery), hintMost)
	}
	from, to := info.SuggestedWindow.Start, info.SuggestedWindow.End
	if from.IsZero() || !to.After(from) {
		return at, wait, nil
	}
	return from.Add(rand.N(to.Sub(from))), wait, nil // anywhere in it, so that not everybody comes at once
}

// hintID is the name under which an authority knows a certificate, "" when that does not say who made it.
func hintID(leaf *x509.Certificate) string {
	serial := leaf.SerialNumber.Bytes()
	if len(leaf.AuthorityKeyId) == 0 || len(serial) == 0 {
		return ""
	}
	if serial[0]&0x80 != 0 { // as it stands in the certificate, where such a number would be a negative one
		serial = append([]byte{0}, serial...)
	}
	return base64.RawURLEncoding.EncodeToString(leaf.AuthorityKeyId) + "." + base64.RawURLEncoding.EncodeToString(serial)
}

func askJSON(ctx context.Context, hc *http.Client, address string, out any) (http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "gocker")
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the authority answers with status %d", res.StatusCode)
	}
	return res.Header, json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(out)
}

// hints asks about one certificate, the one that waits longest. Once a minute is enough for all of them.
func (c *certs) hints(ctx context.Context) {
	c.mu.Lock()
	var s *certState
	var host string
	now := c.now()
	for h, x := range c.state {
		if x.cert == nil || x.running != nil || x.hintAt.After(now) && x.hintAt.Sub(now) <= hintMost || x.due(now) || c.name(h) == "" {
			continue
		}
		if s == nil || x.hintAt.Before(s.hintAt) {
			s, host = x, h
		}
	}
	if s == nil {
		c.mu.Unlock()
		return
	}
	leaf := s.cert.Leaf
	c.mu.Unlock()

	ask, cancel := context.WithTimeout(ctx, 30*time.Second)
	at, wait, err := c.hint(ask, leaf)
	cancel()
	if err != nil {
		slog.Debug("the authority did not say when to renew", "host", host, "err", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if s.cert == nil || s.cert.Leaf != leaf {
		return // it was renewed meanwhile
	}
	s.hintAt = c.now().Add(wait)
	if err != nil {
		return // what it said before still counts
	}
	if s.renewAt = at; !at.IsZero() && s.cause == nil {
		// After a new certificate nothing is tried for long. The authority may shorten that, but not to less than a day.
		if early := s.last.Add(24 * time.Hour); early.Before(s.next) {
			s.next = early
		}
	}
}
