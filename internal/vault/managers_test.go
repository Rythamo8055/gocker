package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type m = map[string]any

func answerJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// seal is the opposite of bitwardenKeys.read.
func (k bitwardenKeys) seal(text string) string {
	pad := aes.BlockSize - len(text)%aes.BlockSize
	data := append([]byte(text), []byte(strings.Repeat(string(rune(pad)), pad))...)
	iv := make([]byte, aes.BlockSize)
	_, _ = rand.Read(iv)
	block, _ := aes.NewCipher(k.open[:])
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(data, data)
	h := hmac.New(sha256.New, k.proof[:])
	h.Write(iv)
	h.Write(data)
	b := base64.StdEncoding.EncodeToString
	return "2." + b(iv) + "|" + b(data) + "|" + b(h.Sum(nil))
}

const (
	bwOrg     = "4b9d0f1c-6f0e-4a57-9d5a-b1f000a1b2c3"
	bwAccount = "ec2c1d46-6a4b-4751-a310-af9601317f2d"
	bwMail    = "be8e0ad8-d545-4017-a55a-b02f014d4158"
	bwPort    = "0c1d2e3f-aaaa-4bbb-8ccc-b02f014d4158"
	bwTwinA   = "11111111-aaaa-4bbb-8ccc-b02f014d4158"
	bwTwinB   = "22222222-aaaa-4bbb-8ccc-b02f014d4158"
	bwEmpty   = "33333333-aaaa-4bbb-8ccc-b02f014d4158"
	bwSpoilt  = "44444444-aaaa-4bbb-8ccc-b02f014d4158"
)

// fakeBitwarden is a server of one's own with a machine account. Bitwarden's program works with it too, see TestRealManagers.
type fakeBitwarden struct {
	*httptest.Server
	token  string
	logins int
	fail   int // the status of every answer behind the sign-in, 0 = all is well
}

func newBitwarden(t *testing.T) *fakeBitwarden {
	f := makeBitwarden(t)
	f.Start()
	t.Cleanup(f.Close)
	return f
}

func makeBitwarden(t *testing.T) *fakeBitwarden {
	seed, org := make([]byte, 16), make([]byte, 64)
	_, _ = rand.Read(seed)
	_, _ = rand.Read(org)
	last := base64.StdEncoding.EncodeToString(seed)
	outer, err := tokenKeys(last)
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := keysOf(org)
	f := &fakeBitwarden{token: "0." + bwAccount + "." + goodKey + ":" + last}
	now := time.Now()
	part := func(v any) string { raw, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(raw) }
	pass := part(m{"alg": "RS256", "typ": "JWT"}) + "." + part(m{"nbf": now.Unix(), "exp": now.Add(time.Hour).Unix(), "iss": "http://localhost", "client_id": bwAccount,
		"sub": bwAccount, "type": "ServiceAccount", "organization": bwOrg, "scope": []string{"api.secrets"}, "jti": "1", "iat": now.Unix()}) + "." + base64.RawURLEncoding.EncodeToString([]byte("signature"))
	secret := func(id, name, value string) m {
		at := now.UTC().Format(time.RFC3339Nano)
		return m{"object": "secret", "id": id, "organizationId": bwOrg, "key": keys.seal(name), "value": value, "note": keys.seal(""), "creationDate": at, "revisionDate": at, "projects": []any{}, "read": true, "write": false}
	}
	all := map[string]m{
		bwMail: secret(bwMail, "SMTP_PASSWORD", keys.seal("pä$$ w")), bwPort: secret(bwPort, "blog/db", keys.seal(`{"password":"p w","port":5432}`)),
		bwTwinA: secret(bwTwinA, "TWIN", keys.seal("a")), bwTwinB: secret(bwTwinB, "TWIN", keys.seal("b")),
		bwEmpty: secret(bwEmpty, "EMPTY", ""), bwSpoilt: secret(bwSpoilt, "SPOILT", outer.seal("sealed with another key")),
	}
	f.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/identity/connect/token" {
			f.logins++
			_ = r.ParseForm()
			for field, want := range map[string]string{"grant_type": "client_credentials", "scope": "api.secrets", "client_id": bwAccount, "client_secret": goodKey} {
				if r.PostForm.Get(field) != want || r.Method != "POST" {
					answerJSON(w, 400, m{"error": "invalid_client"})
					return
				}
			}
			inner, _ := json.Marshal(m{"encryptionKey": org})
			answerJSON(w, 200, m{"access_token": pass, "expires_in": 3600, "token_type": "Bearer", "scope": "api.secrets", "encrypted_payload": outer.seal(string(inner))})
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+pass {
			answerJSON(w, 401, m{})
			return
		}
		if f.fail != 0 {
			answerJSON(w, f.fail, m{"message": hidden})
			return
		}
		if r.URL.Path == "/api/organizations/"+bwOrg+"/secrets" {
			var list []m
			for _, s := range all {
				short := m{}
				for k, v := range s {
					if k != "value" && k != "note" {
						short[k] = v
					}
				}
				list = append(list, short)
			}
			answerJSON(w, 200, m{"object": "SecretsWithProjectsList", "secrets": list, "projects": []any{}})
			return
		}
		if s := all[strings.TrimPrefix(r.URL.Path, "/api/secrets/")]; s != nil && r.Method == "GET" {
			answerJSON(w, 200, s)
			return
		}
		answerJSON(w, 404, m{"message": "Resource not found.", "object": "error"})
	}))
	return f
}

// ownAuthority gives a stand-in a certificate for this machine and returns the file with the authority behind it.
func ownAuthority(t *testing.T) (*tls.Config, string) {
	make := func(c, parent *x509.Certificate, signer *ecdsa.PrivateKey) ([]byte, *ecdsa.PrivateKey) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		if signer == nil {
			signer = key
		}
		c.NotBefore, c.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour)
		der, err := x509.CreateCertificate(rand.Reader, c, parent, &key.PublicKey, signer)
		if err != nil {
			t.Fatal(err)
		}
		return der, key
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Gocker test"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	root, rootKey := make(ca, ca, nil)
	leaf, leafKey := make(&x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}, ca, rootKey)
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root}), 0o600); err != nil {
		t.Fatal(err)
	}
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leaf}, PrivateKey: leafKey}}}, file
}

const (
	oneVault = "ytrfte14kw1uex5txaore1emkz"
	oneItem  = "2fcbqwe9ndg175zg2dzwftvkpa"
	oneTwinA = "aaaaqwe9ndg175zg2dzwftvkpa"
	oneTwinB = "bbbbqwe9ndg175zg2dzwftvkpa"
	oneKey   = "fieldidfieldidfieldid12345"
)

// newConnect is a Connect server with the answers its documentation shows. The program op works with it too.
func newConnect(t *testing.T) *httptest.Server {
	vaults := []m{{"id": oneVault, "name": "My Apps", "attributeVersion": 1, "contentVersion": 1, "items": 3, "type": "USER_CREATED"}}
	at := "2026-12-01T10:00:00Z"
	item := func(id, title string, more m) m {
		out := m{"id": id, "title": title, "version": 1, "vault": m{"id": oneVault, "name": "My Apps"}, "category": "LOGIN", "createdAt": at, "updatedAt": at, "lastEditedBy": oneVault}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	field := func(section, id, label, value string) m {
		out := m{"id": id, "type": "CONCEALED", "label": label, "value": value}
		if section != "" {
			out["section"] = m{"id": section}
		}
		if value == "" {
			delete(out, "value")
		}
		return out
	}
	full := map[string]m{
		oneItem: item(oneItem, `Mail "new"`, m{"sections": []m{{"id": "s1", "label": "Server One"}, {"id": "s2", "label": "Server Two"}}, "fields": []m{
			field("", "username", "username", "me"), field("", "password", "password", "p w"), field("", "notesPlain", "notesPlain", ""),
			field("s1", oneKey, "Access Key", "one"), field("s2", "k2", "Access Key", "two"), field("s2", "k3", "port", "5432"), field("s2", "k4", "password", "inside"),
		}}),
		oneTwinA: item(oneTwinA, "Twin", nil), oneTwinB: item(oneTwinB, "Twin", nil),
	}
	short := []m{item(oneItem, `Mail "new"`, nil), item(oneTwinA, "Twin", nil), item(oneTwinB, "Twin", nil)}
	matching := func(all []m, attribute, filter string) []m {
		if filter == "" {
			return all
		}
		var want string
		if text, ok := strings.CutPrefix(filter, attribute+" eq "); !ok || json.Unmarshal([]byte(text), &want) != nil {
			t.Errorf("filter %s", filter)
		}
		out := []m{}
		for _, x := range all {
			if is, _ := x[attribute].(string); is == want {
				out = append(out, x)
			}
		}
		return out
	}
	for _, v := range vaults {
		v["title"] = v["name"] // op asks for the title, the documentation says name
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refuse := func(status int, text string) { answerJSON(w, status, m{"status": status, "message": text + hidden}) }
		path, filter := strings.TrimPrefix(r.URL.Path, "/v1/vaults"), r.URL.Query().Get("filter")
		switch id, _ := strings.CutPrefix(path, "/"+oneVault+"/items/"); {
		case r.URL.Path == "/heartbeat":
			_, _ = w.Write([]byte("."))
		case r.URL.Path == "/health":
			answerJSON(w, 200, m{"name": "1Password Connect API", "version": "1.8.0", "dependencies": []any{}})
		case r.Header.Get("Authorization") == "Bearer empty" && path == "":
			answerJSON(w, 200, []m{})
		case r.Header.Get("Authorization") != "Bearer "+goodKey:
			refuse(401, "Invalid token signature")
		case path == "":
			answerJSON(w, 200, matching(vaults, "title", filter))
		case path == "/"+oneVault:
			answerJSON(w, 200, vaults[0])
		case path == "/"+oneVault+"/items":
			answerJSON(w, 200, matching(short, "title", filter))
		case full[id] != nil:
			answerJSON(w, 200, full[id])
		case strings.HasPrefix(path, "/zzz"):
			refuse(403, "vault is not in scope")
		default:
			refuse(404, "not found")
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A client for one place, made as the panel makes it.
func readAt(t *testing.T, c Client, place string) (string, error) {
	t.Helper()
	if err := c.Clean(); err != nil {
		return "", err
	}
	path, field, err := c.Split(place)
	if err != nil {
		return "", err
	}
	fields, err := c.Read(t.Context(), path)
	if err != nil {
		for _, no := range []string{hidden, goodKey} {
			if strings.Contains(err.Error(), no) {
				t.Errorf("the error tells too much: %v", err)
			}
		}
		return "", err
	}
	value, ok := fields[field]
	if !ok {
		return "", ErrMissing
	}
	return value, nil
}

type wanted struct {
	value string
	err   error
}

func TestOnePassword(t *testing.T) {
	srv := newConnect(t)
	c := Client{Kind: OnePassword, Address: srv.URL + "/v1/", Token: goodKey}
	for place, want := range map[string]wanted{
		`op://My Apps/Mail "new"/password`:               {"p w", nil}, // the one outside of all sections comes first
		`My Apps/Mail "new"/password`:                    {"p w", nil},
		`OP://my apps/mail "NEW"/PASSWORD`:               {"p w", nil},
		"op://" + oneVault + "/" + oneItem + "/username": {"me", nil},
		`op://My Apps/Mail "new"/Server One/Access Key`:  {"one", nil},
		`op://My Apps/Mail "new"/server two/access key`:  {"two", nil},
		`op://My Apps/Mail "new"/s2/k2`:                  {"two", nil},
		`op://My Apps/Mail "new"/` + oneKey:              {"one", nil},
		`op://My Apps/Mail "new"/Server Two/password`:    {"inside", nil},
		`op://My Apps/Mail "new"/port`:                   {"5432", nil},
		`op://My Apps/Mail "new"/Access Key`:             {"", ErrMissing}, // which one?
		`op://My Apps/Mail "new"/notesPlain`:             {"", ErrMissing}, // empty
		`op://My Apps/Mail "new"/none`:                   {"", ErrMissing},
		`op://My Apps/Nothing/password`:                  {"", ErrMissing},
		`op://Nothing/Mail/password`:                     {"", ErrMissing},
		`op://My Apps/Twin/password`:                     {"", ErrTwice},
		"op://zzzfte14kw1uex5txaore1emkz/x/password":     {"", ErrRights},
		"op://My Apps/Mail":                              {"", ErrPlace},
		"op://My Apps/Mail/a/b/c":                        {"", ErrPlace},
		"op://My Apps//password":                         {"", ErrPlace},
		"":                                               {"", ErrPlace},
	} {
		if got, err := readAt(t, c, place); got != want.value || !errors.Is(err, want.err) {
			t.Errorf("%s: %q %v, want %q %v", place, got, err, want.value, want.err)
		}
	}
	for token, want := range map[string]error{goodKey: nil, "wrong": ErrKey, "empty": ErrRights} {
		c.Token = token
		if err := c.Clean(); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Look(t.Context()); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", token, err, want)
		}
	}
	c.Token = "wrong"
	if _, err := readAt(t, c, "op://My Apps/Mail/password"); !errors.Is(err, ErrKey) {
		t.Error(err)
	}
	// Something else answers there.
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }))
	defer page.Close()
	c.Address = page.URL
	if _, err := c.Look(t.Context()); !errors.Is(err, ErrAddress) {
		t.Error(err)
	}
}

func TestBitwarden(t *testing.T) {
	f := newBitwarden(t)
	c := Client{Kind: Bitwarden, Address: f.URL, Token: f.token}
	for place, want := range map[string]wanted{
		"SMTP_PASSWORD":         {"pä$$ w", nil},
		bwMail:                  {"pä$$ w", nil},
		strings.ToUpper(bwMail): {"pä$$ w", nil},
		"blog/db#password":      {"p w", nil},
		bwPort + "#port":        {"5432", nil},
		"EMPTY":                 {"", nil},
		"smtp_password":         {"", ErrMissing},
		"blog/db#none":          {"", ErrMissing},
		"TWIN":                  {"", ErrTwice},
		bwTwinB:                 {"b", nil},
		"SPOILT":                {"", ErrUnfit},
		bwOrg:                   {"", ErrMissing}, // no secret has this ID
		"":                      {"", ErrPlace},
	} {
		if got, err := readAt(t, c, place); got != want.value || !errors.Is(err, want.err) {
			t.Errorf("%s: %q %v, want %q %v", place, got, err, want.value, want.err)
		}
	}
	f.logins = 0
	for range 3 {
		if _, err := c.Read(t.Context(), bwMail); err != nil {
			t.Fatal(err)
		}
	}
	if f.logins != 1 {
		t.Errorf("signed in %d times for three values", f.logins)
	}
	for status, want := range map[int]error{403: ErrRights, 404: ErrMissing, 429: ErrBusy} {
		f.fail = status
		if _, err := readAt(t, Client{Kind: Bitwarden, Address: f.URL, Token: f.token}, bwMail); !errors.Is(err, want) {
			t.Errorf("%d: %v", status, err)
		}
	}
	f.fail = 0
	first, last, _ := strings.Cut(f.token, ":")
	for name, token := range map[string]string{
		"another account":  strings.Replace(f.token, "ec2c", "ec2d", 1),
		"a wrong secret":   strings.Replace(f.token, goodKey, "other", 1),
		"a wrong last key": first + ":" + base64.StdEncoding.EncodeToString(make([]byte, 16)),
	} {
		c := Client{Kind: Bitwarden, Address: f.URL, Token: token}
		if _, err := c.Look(t.Context()); !errors.Is(err, ErrKey) || c.pass != "" {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, token := range []string{"x", "1" + f.token[1:], first, last, f.token + "x", "0.id.secret:" + last} {
		c := Client{Kind: Bitwarden, Token: token}
		if err := c.Clean(); err != Wrong("token") {
			t.Errorf("%q: %v", token, err)
		}
	}
}

func TestBitwardenAddress(t *testing.T) {
	for in, want := range map[string][2]string{
		"":                               {"https://bitwarden.com", "https://api.bitwarden.com"},
		"https://vault.bitwarden.com/#/": {"", ""},
		"https://vault.bitwarden.com":    {"https://bitwarden.com", "https://api.bitwarden.com"},
		"vault.bitwarden.eu":             {"https://bitwarden.eu", "https://api.bitwarden.eu"},
		"https://bw.example.com/":        {"https://bw.example.com", "https://bw.example.com/api"},
		"https://bitwarden.example.com":  {"https://bitwarden.example.com", "https://bitwarden.example.com/api"},
		"https://bitwarden.community":    {"https://bitwarden.community", "https://bitwarden.community/api"},
		"https://notbitwarden.com":       {"https://notbitwarden.com", "https://notbitwarden.com/api"},
		"http://bw.example.com":          {"", ""},
	} {
		c := Client{Kind: Bitwarden, Address: in}
		err := c.Clean()
		if want[0] == "" {
			if err == nil {
				t.Errorf("%s was taken: %+v", in, c)
			}
			continue
		}
		if err != nil || c.Address != want[0] || c.bitwardenPart("api") != want[1] {
			t.Errorf("%s: %q %q %v", in, c.Address, c.bitwardenPart("api"), err)
		}
	}
}

// The derivation is held against a pair that is public, and a changed text is never opened.
func TestBitwardenKeys(t *testing.T) {
	k, err := tokenKeys("X8vbvA0bduihIDe/qrzIQQ==")
	if err != nil {
		t.Fatal(err)
	}
	if got := base64.StdEncoding.EncodeToString(append(k.open[:], k.proof[:]...)); got != "H9/oIRLtL9nGCQOVDjSMoEbJsjWXSOCb3qeyDt6ckzS3FhyboEDWyTP/CQfbIszNmAVg2ExFganG1FVFGXO/Jg==" {
		t.Error(got)
	}
	for _, text := range []string{"", "a", strings.Repeat("x", 16), strings.Repeat("ü", 100)} {
		sealed := k.seal(text)
		if got, err := k.read(sealed); err != nil || string(got) != text {
			t.Errorf("%q: %q %v", text, got, err)
		}
		for i := range sealed {
			changed := []byte(sealed)
			if changed[i] ^= 1; string(changed) == sealed {
				continue
			}
			if got, err := k.read(string(changed)); err == nil && string(got) != text { // the last bits of base64 may mean nothing
				t.Fatalf("a changed text was opened: %q", got)
			}
		}
	}
	for _, bad := range []string{"", "2.", "2.||", "0.a|b", "nonsense", strings.Replace(k.seal("a"), "2.", "1.", 1)} {
		if _, err := k.read(bad); err == nil {
			t.Errorf("%q was opened", bad)
		}
	}
}

// TestRealManagers lets the programs of the two companies read from our stand-ins. They would refuse a sign-in, an
// encryption or an answer that is not as at their own servers, so what Gocker understands there is right too.
//
//	GOCKER_BWS=/path/to/bws GOCKER_OP=/path/to/op go test -run TestRealManagers ./internal/vault/
func TestRealManagers(t *testing.T) {
	bws, op := os.Getenv("GOCKER_BWS"), os.Getenv("GOCKER_OP")
	if bws == "" && op == "" {
		t.Skip("set GOCKER_BWS and GOCKER_OP to the programs of Bitwarden and 1Password")
	}
	run := func(program string, env []string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), program, args...)
		home := t.TempDir()
		cmd.Env = append([]string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "PATH=" + os.Getenv("PATH")}, env...)
		var said strings.Builder
		cmd.Stderr = &said
		out, err := cmd.Output()
		if err != nil {
			t.Errorf("%s %v: %v\n%s", program, args, err, said.String())
		}
		return string(out)
	}
	if bws != "" {
		f := makeBitwarden(t)
		var authority string
		f.TLS, authority = ownAuthority(t) // bws speaks only https
		f.StartTLS()
		defer f.Close()
		var one struct{ Key, Value string }
		out := run(bws, []string{"BWS_ACCESS_TOKEN=" + f.token, "SSL_CERT_FILE=" + authority}, "secret", "get", bwMail, "--server-url", f.URL, "--output", "json")
		if _ = json.Unmarshal([]byte(out), &one); one.Key != "SMTP_PASSWORD" || one.Value != "pä$$ w" {
			t.Errorf("bws read %s", out)
		}
	}
	if op != "" {
		srv := newConnect(t)
		env := []string{"OP_CONNECT_HOST=" + srv.URL, "OP_CONNECT_TOKEN=" + goodKey}
		c := Client{Kind: OnePassword, Address: srv.URL, Token: goodKey}
		// op refuses a name that fits several fields, also when one of them is outside of all sections, and minds capital
		// letters when it asks a Connect server.
		for _, place := range []string{"op://My Apps/" + oneItem + "/username", "op://" + oneVault + "/" + oneItem + "/Server Two/Access Key",
			"op://My Apps/" + oneItem + "/Server Two/password", "op://My Apps/" + oneItem + "/" + oneKey} {
			ours, err := readAt(t, c, place)
			if theirs := run(op, env, "read", "--no-newline", place); err != nil || theirs != ours || ours == "" {
				t.Errorf("%s: op read %q, Gocker %q %v", place, theirs, ours, err)
			}
		}
	}
}
