package proxy

import (
	"context"
	"crypto/x509"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

// The example of RFC 9773, and a number that would be negative without a zero in front.
func TestNameOfACertificateForItsAuthority(t *testing.T) {
	leaf := &x509.Certificate{
		AuthorityKeyId: []byte{0x69, 0x88, 0x5b, 0x6b, 0x87, 0x46, 0x40, 0x41, 0xe1, 0xb3, 0x7b, 0x84, 0x7b, 0xa0, 0xae, 0x2c, 0xde, 0x01, 0xc8, 0xd4},
		SerialNumber:   new(big.Int).SetBytes([]byte{0x87, 0x65, 0x43, 0x21}),
	}
	if got := hintID(leaf); got != "aYhba4dGQEHhs3uEe6CuLN4ByNQ.AIdlQyE" {
		t.Error(got)
	}
	if got := hintID(&x509.Certificate{SerialNumber: big.NewInt(5)}); got != "" {
		t.Error(got)
	}
}

func TestAuthoritySaysWhenToRenew(t *testing.T) {
	b := newBench(t, "a.example.com")
	asked, at, fail := 0, time.Time{}, error(nil)
	b.hint = func(context.Context, *x509.Certificate) (time.Time, time.Duration, error) {
		asked++
		return at, hintEvery, fail
	}
	day := 24 * time.Hour
	look := func(d time.Duration) int { n := b.after(t, d); b.hints(t.Context()); return n }
	look(0)
	for range 60 {
		look(time.Minute)
	}
	if asked != 1 {
		t.Fatalf("asked %d times in an hour", asked)
	}
	// It takes the certificate back on the third day.
	at = b.clock.Add(2 * day)
	look(6 * time.Hour)
	if n := look(day); n != 0 {
		t.Fatal("renewed too early")
	}
	fail = errors.New("away") // what it said before still counts
	look(7 * time.Hour)
	if n := look(12 * time.Hour); n != 1 {
		t.Fatalf("%d tries when the time has come", n)
	}
	// An authority that always says "now" gets one question a day and not one a minute.
	fail = nil
	n := 0
	for range 4 * 24 {
		at = b.clock.Add(-time.Hour)
		n += look(time.Hour)
	}
	if n < 3 || n > 4 {
		t.Errorf("renewed %d times in four days", n)
	}
	// Without a word it is the last third of its life, as ever.
	at = time.Time{}
	look(day)
	for d := 0; d < 55; d++ {
		if look(day) != 0 {
			t.Fatalf("renewed after %d days", d)
		}
	}
	n = 0
	for range 8 {
		n += look(day)
	}
	if n != 1 {
		t.Errorf("%d tries at the end", n)
	}
}

func TestAskTheAuthority(t *testing.T) {
	ca := newAuthority(t, checkHTTP)
	i := newIssuer(Options{CertDir: t.TempDir(), ACME: ca.client()}, nil)
	leaf := &x509.Certificate{AuthorityKeyId: []byte{1, 2}, SerialNumber: big.NewInt(3)}
	if at, wait, err := i.hint(t.Context(), leaf); err == nil || !at.IsZero() || wait != hintEvery {
		t.Errorf("one it does not know: %v %v %v", at, wait, err)
	}
	from, to := time.Now().Add(time.Hour).UTC(), time.Now().Add(2*time.Hour).UTC()
	ca.mu.Lock()
	ca.window = [2]time.Time{from, to}
	ca.mu.Unlock()
	at, wait, err := i.hint(t.Context(), leaf)
	if err != nil || at.Before(from) || at.After(to) || wait != 6*time.Hour {
		t.Errorf("%v %v %v", at, wait, err)
	}
	ca.mu.Lock()
	defer ca.mu.Unlock()
	if len(ca.asked) != 2 || ca.asked[1] != "AQI.Aw" || ca.accounts != 0 {
		t.Errorf("%v, %d accounts", ca.asked, ca.accounts)
	}
	i.authority = func() core.Authority { return core.Authority{URL: "http://127.0.0.1:1/none"} }
	if _, _, err := i.hint(t.Context(), leaf); err == nil {
		t.Error("an authority that is not there answered")
	}
}
