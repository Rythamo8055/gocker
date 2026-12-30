package update

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/boracomet/gocker/internal/core"
)

// Signers are the public keys whose owners may publish Gocker, base64, separated by commas. The checksums of every
// version are signed with one of them, on a machine that is not GitHub: whoever gets into the repository can publish
// files there, but no panel installs them. The second key is a spare that lies somewhere safe, for the day the first
// one is lost. While there is none, nothing is signed. The tests build programs with a key of their own.
var Signers = ""

const signName = sumsName + ".sig"

var errNotSigned = &core.Error{Code: "update_not_signed", Status: http.StatusConflict, Message: core.T(
	"This version does not carry the signature of the people who make Gocker yet, so it is not installed. That normally follows shortly after a version is published.",
	"Bu sürümde Gocker'ı yapanların imzası henüz yok, bu yüzden kurulmuyor. İmza normalde sürüm yayınlandıktan kısa süre sonra gelir.")}

// Statement is what gets signed. With the version in it, the files of one version cannot be passed off as another.
func Statement(tag string, sums []byte) []byte {
	return append([]byte("gocker "+tag+"\n"), sums...)
}

// Signed reports whether one of the signers vouches for these checksums of a version.
func Signed(signers, tag string, sums []byte, signature string) bool {
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature))
	if err != nil {
		return false
	}
	for k := range strings.SplitSeq(signers, ",") {
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(k))
		if err == nil && len(key) == ed25519.PublicKeySize && ed25519.Verify(key, Statement(tag, sums), sig) {
			return true
		}
	}
	return false
}

// vouched makes sure that the checksums of a release are signed.
func (s *source) vouched(ctx context.Context, r *release, sums []byte) error {
	if Signers == "" {
		return nil
	}
	a := r.asset(signName)
	if a == nil {
		return errNotSigned
	}
	sig, err := s.small(ctx, r, a)
	if err != nil {
		return err
	}
	if !Signed(Signers, r.Tag, sums, string(sig)) {
		return errDamaged.With(errors.New("the signature is not by somebody who may publish Gocker"))
	}
	return nil
}

// small reads one of the little files of a release.
func (s *source) small(ctx context.Context, r *release, a *asset) ([]byte, error) {
	res, err := s.get(ctx, a.URL, "application/octet-stream", r.token, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errOffline.With(errors.New(res.Status))
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, errOffline.With(err)
	}
	return b, nil
}
