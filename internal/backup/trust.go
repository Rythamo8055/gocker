package backup

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
)

// signsIn tells that a storage is a folder on another computer, where one signs in with a name and a password.
func (r remote) signsIn() bool {
	for _, scheme := range []string{sftpScheme, davScheme, ftpsScheme} {
		if strings.HasPrefix(r.Endpoint, scheme) {
			return true
		}
	}
	return false
}

// boxURL reads the address of such a computer.
func boxURL(endpoint string) (*url.URL, error) {
	u, err := url.Parse(endpoint)
	if err != nil || !(remote{Endpoint: endpoint}).signsIn() || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "davs" && strings.Trim(u.Path, "/") != "" {
		return nil, core.Bad("endpoint", "bad_endpoint", core.T(
			"Type the address like this: sftp://nas.example.com, ftps://nas.example.com or davs://cloud.example.com/remote.php/dav/files/ada. Put the port behind the name when it is another one than usual, for example sftp://nas.example.com:23.",
			"Adresi şöyle yazın: sftp://nas.example.com, ftps://nas.example.com ya da davs://bulut.example.com/remote.php/dav/files/ada. Port alışılmış olandan farklıysa adın arkasına ekleyin, örneğin sftp://nas.example.com:23."))
	}
	return u, nil
}

func hostPort(u *url.URL, usual string) string {
	if p := u.Port(); p != "" {
		usual = p
	}
	return net.JoinHostPort(u.Hostname(), usual)
}

func printOf(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// trust says whom to believe. A computer at home often has a certificate that it made itself: then somebody has looked
// at its fingerprint, and from there on it is this one or none. Without a fingerprint the usual authorities count.
func trust(host, print string) *tls.Config {
	c := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host}
	if print != "" {
		c.InsecureSkipVerify = true // instead of it:
		c.VerifyConnection = func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 || printOf(s.PeerCertificates[0]) != print {
				return errOtherKey
			}
			return nil
		}
	}
	return c
}

// lookAtCert returns the fingerprint of a computer with TLS, "" when a known authority vouches for it. No password is sent.
func lookAtCert(ctx context.Context, u *url.URL) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	seen, host := "", u.Hostname()
	look := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host, InsecureSkipVerify: true, VerifyConnection: func(s tls.ConnectionState) error {
		more := x509.NewCertPool()
		for _, c := range s.PeerCertificates[1:] {
			more.AddCert(c)
		}
		if _, err := s.PeerCertificates[0].Verify(x509.VerifyOptions{DNSName: host, Intermediates: more}); err != nil {
			seen = printOf(s.PeerCertificates[0])
		}
		return nil
	}}
	if u.Scheme == "ftps" {
		c, err := dialFTPS(ctx, hostPort(u, "21"), look)
		if err != nil {
			return "", err
		}
		return seen, c.Close()
	}
	conn, err := (&tls.Dialer{NetDialer: &net.Dialer{Timeout: 15 * time.Second, Control: httpx.NotHidden}, Config: look}).DialContext(ctx, "tcp", hostPort(u, "443"))
	if err != nil {
		return "", err
	}
	return seen, conn.Close()
}
