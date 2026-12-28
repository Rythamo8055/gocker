package vault

import (
	"bytes"
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/boracomet/gocker/internal/lazyre"
)

// The parts of two password managers that are made for servers.
const (
	OnePassword = "1password" // through a Connect server of one's own
	Bitwarden   = "bitwarden" // Secrets Manager, not the vault with people's passwords
)

const bitwardenCloud = "https://bitwarden.com"

var (
	oneID          = lazyre.New(`^[a-z0-9]{26}$`)
	bitwardenID    = lazyre.New(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	bitwardenToken = lazyre.New(`^0\.([0-9a-fA-F-]{36})\.([^:.\s]+):([A-Za-z0-9+/]{22}==)$`)
)

// splitOne takes a secret reference apart, op://vault/item/field or op://vault/item/section/field, as 1Password copies it:
// https://www.1password.dev/cli/secret-reference-syntax. Capital letters do not matter in one.
func splitOne(place string) (path, field string, ok bool) {
	if len(place) > 5 && strings.EqualFold(place[:5], "op://") {
		place = place[5:]
	}
	parts := strings.Split(place, "/")
	if len(parts) != 3 && len(parts) != 4 {
		return "", "", false
	}
	for i, p := range parts {
		if parts[i] = strings.TrimSpace(p); parts[i] == "" {
			return "", "", false
		}
	}
	return parts[0] + "/" + parts[1], strings.ToLower(strings.Join(parts[2:], "/")), true
}

type oneThing struct {
	ID    string `json:"id"`
	Name  string `json:"name"`  // of a vault
	Title string `json:"title"` // of an item
}

// findOne returns the ID of the vault or item with this name. Two items may share a name; then only the ID will do.
//
// The whole list is read when the filter finds nothing: whether it minds capital letters is written nowhere.
func (c *Client) findOne(ctx context.Context, at, filter, name string) (string, error) {
	if oneID.MatchString(name) {
		return name, nil
	}
	lists := []string{at}
	if filter != "" && !strings.ContainsAny(name, `"\\`) {
		lists = []string{at + "?filter=" + url.QueryEscape(filter+` eq "`+name+`"`), at}
	}
	for _, list := range lists {
		var all []oneThing
		if err := c.get(ctx, list, c.Token, &all); err != nil {
			return "", err
		}
		var exact, close []string
		for _, x := range all {
			switch is := cmp.Or(x.Name, x.Title); {
			case is == name:
				exact = append(exact, x.ID)
			case strings.EqualFold(is, name):
				close = append(close, x.ID)
			}
		}
		if len(exact) == 0 {
			exact = close
		}
		switch {
		case len(exact) == 0:
		case len(exact) > 1:
			return "", ErrTwice
		case !oneID.MatchString(exact[0]):
			return "", ErrAddress
		default:
			return exact[0], nil
		}
	}
	return "", ErrMissing
}

// readOne returns the fields of an item under their names and IDs, those in a section also as section/field.
// https://www.1password.dev/connect/api-reference/
func (c *Client) readOne(ctx context.Context, path string) (map[string]string, error) {
	vault, item, _ := strings.Cut(path, "/")
	at := c.Address + "/v1/vaults"
	id, err := c.findOne(ctx, at, "", vault) // few, and their filter is described in two ways
	if err != nil {
		return nil, err
	}
	at += "/" + id + "/items"
	if id, err = c.findOne(ctx, at, "title", item); err != nil {
		return nil, err
	}
	var out struct {
		ID       string `json:"id"`
		Sections []struct{ ID, Label string }
		Fields   []struct {
			ID, Label string
			Value     *string
			Section   *struct{ ID string }
		}
	}
	if err := c.get(ctx, at+"/"+id, c.Token, &out); err != nil {
		return nil, err
	}
	if out.ID == "" {
		return nil, ErrAddress
	}
	sections := map[string]string{}
	for _, s := range out.Sections {
		sections[s.ID] = s.Label
	}
	// A name that fits several fields fits none: better no value than the wrong one. One outside of all sections comes first.
	loose, inside := map[string][]string{}, map[string][]string{}
	add := func(to map[string][]string, value string, names ...string) {
		seen := map[string]bool{}
		for _, n := range names {
			if n = strings.ToLower(strings.TrimSpace(n)); n != "" && !seen[n] {
				seen[n] = true
				to[n] = append(to[n], value)
			}
		}
	}
	for _, f := range out.Fields {
		if f.Value == nil {
			continue // empty
		}
		if f.Section == nil || f.Section.ID == "" {
			add(loose, *f.Value, f.Label, f.ID)
			continue
		}
		names := []string{f.Label, f.ID}
		for _, s := range []string{f.Section.ID, sections[f.Section.ID]} {
			if s != "" {
				names = append(names, s+"/"+f.Label, s+"/"+f.ID)
			}
		}
		add(inside, *f.Value, names...)
	}
	fields := map[string]string{}
	for _, from := range []map[string][]string{inside, loose} {
		for name, values := range from {
			if len(values) == 1 {
				fields[name] = values[0]
			} else {
				delete(fields, name)
			}
		}
	}
	return fields, nil
}

// lookOne tries the token. Connect answers with the vaults it may read; without any it can do nothing.
func (c *Client) lookOne(ctx context.Context) error {
	var all []oneThing
	if err := c.get(ctx, c.Address+"/v1/vaults", c.Token, &all); err != nil {
		return err
	}
	if len(all) == 0 {
		return ErrRights
	}
	return nil
}

// bitwardenAt brings the address of Bitwarden into one form: that of the web page, without a name in front in the cloud.
func bitwardenAt(in string) (string, error) {
	if strings.TrimSpace(in) == "" {
		return bitwardenCloud, nil
	}
	if !strings.Contains(in, "://") {
		in = "https://" + in
	}
	at, err := CleanAddress(in)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(at)
	if err != nil {
		return "", ErrAddress
	}
	for _, cloud := range []string{"bitwarden.com", "bitwarden.eu"} {
		if host := strings.ToLower(u.Hostname()); host == cloud || strings.HasSuffix(host, "."+cloud) {
			return "https://" + cloud, nil
		}
	}
	return at, nil
}

// bitwardenPart is where one of its services answers: https://bitwarden.com/help/bitwarden-addresses/. A server of one's
// own has all of them under one name.
func (c *Client) bitwardenPart(name string) string {
	if cloud, ok := strings.CutPrefix(c.Address, "https://bitwarden."); ok && (cloud == "com" || cloud == "eu") {
		return "https://" + name + ".bitwarden." + cloud
	}
	return c.Address + "/" + name
}

// bitwardenKeys are for one kind of text: half of them opens it, the other half proves that nobody changed it.
type bitwardenKeys struct{ open, proof [32]byte }

func keysOf(raw []byte) (k bitwardenKeys, ok bool) {
	if len(raw) != 64 {
		return k, false
	}
	return bitwardenKeys{[32]byte(raw[:32]), [32]byte(raw[32:])}, true
}

// tokenKeys makes the keys for the answer to the sign-in out of the last part of an access token.
func tokenKeys(part string) (k bitwardenKeys, err error) {
	seed, err := base64.StdEncoding.DecodeString(part)
	if err != nil || len(seed) != 16 {
		return k, ErrKey
	}
	first, err := hkdf.Extract(sha256.New, seed, []byte("bitwarden-accesstoken"))
	if err != nil {
		return k, err
	}
	raw, err := hkdf.Expand(sha256.New, first, "sm-access-token", 64)
	if err != nil {
		return k, err
	}
	k, _ = keysOf(raw)
	return k, nil
}

var errSealed = errors.New("the text cannot be opened with this key")

// read opens a text of the form 2.iv|data|proof: AES-256 in CBC mode, with HMAC-SHA256 over the first two.
func (k bitwardenKeys) read(sealed string) ([]byte, error) {
	kind, rest, _ := strings.Cut(sealed, ".")
	parts := strings.Split(rest, "|")
	if kind != "2" || len(parts) != 3 {
		return nil, errSealed
	}
	var raw [3][]byte
	for i, p := range parts {
		var err error
		if raw[i], err = base64.StdEncoding.DecodeString(p); err != nil {
			return nil, errSealed
		}
	}
	iv, data := raw[0], raw[1]
	h := hmac.New(sha256.New, k.proof[:])
	h.Write(iv)
	h.Write(data)
	if !hmac.Equal(h.Sum(nil), raw[2]) || len(iv) != aes.BlockSize || len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, errSealed
	}
	block, err := aes.NewCipher(k.open[:])
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
	pad := int(out[len(out)-1])
	if pad == 0 || pad > aes.BlockSize || !bytes.Equal(out[len(out)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
		return nil, errSealed
	}
	return out[:len(out)-pad], nil
}

// enterBitwarden signs in as a machine account. The answer holds the key of the organisation, which only the last part of
// the access token opens; that part never leaves this machine.
//
// Bitwarden has no description of this for others. TestRealManagers holds it against their own program.
func (c *Client) enterBitwarden(ctx context.Context) error {
	t := bitwardenToken.FindStringSubmatch(c.Token)
	if t == nil {
		return ErrKey
	}
	keys, err := tokenKeys(t[3])
	if err != nil {
		return err
	}
	body := url.Values{"grant_type": {"client_credentials"}, "scope": {"api.secrets"}, "client_id": {t[1]}, "client_secret": {t[2]}}
	raw, err := c.enterWith(ctx, c.bitwardenPart("identity")+"/connect/token", body.Encode())
	if err != nil {
		return err
	}
	var out struct {
		Sealed string `json:"encrypted_payload"`
	}
	if json.Unmarshal(raw, &out) != nil || out.Sealed == "" {
		c.pass = ""
		return ErrAddress
	}
	inside, err := keys.read(out.Sealed)
	if err != nil {
		c.pass = ""
		return ErrKey // the first two parts are right, the last one is not
	}
	var held struct {
		Key []byte `json:"encryptionKey"`
	}
	_ = json.Unmarshal(inside, &held)
	var ok bool
	if c.keys, ok = keysOf(held.Key); !ok {
		c.pass = ""
		return ErrAddress
	}
	return nil
}

// organisation is written in the pass, a JWT. It only becomes part of an address there, so nobody has to check the pass.
func (c *Client) organisation() string {
	parts := strings.Split(c.pass, ".")
	if len(parts) != 3 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	var in struct{ Organization string }
	if err != nil || json.Unmarshal(raw, &in) != nil || !bitwardenID.MatchString(in.Organization) {
		return ""
	}
	return in.Organization
}

// readBitwarden reads a secret by its ID, or by its name, which only this machine can read.
func (c *Client) readBitwarden(ctx context.Context, path string) (string, error) {
	if c.pass == "" {
		if err := c.enterBitwarden(ctx); err != nil {
			return "", err
		}
	}
	api, id := c.bitwardenPart("api"), path
	if !bitwardenID.MatchString(id) {
		var all struct {
			Secrets []struct{ ID, Key string }
		}
		org := c.organisation()
		if org == "" {
			return "", ErrAddress
		}
		if err := c.get(ctx, api+"/organizations/"+org+"/secrets", c.pass, &all); err != nil {
			return "", err
		}
		id = ""
		for _, s := range all.Secrets {
			name, err := c.keys.read(s.Key)
			switch {
			case err != nil || string(name) != path:
			case id != "":
				return "", ErrTwice
			case !bitwardenID.MatchString(s.ID):
				return "", ErrAddress
			default:
				id = s.ID
			}
		}
		if id == "" {
			return "", ErrMissing
		}
	}
	var out struct{ Value *string }
	if err := c.get(ctx, api+"/secrets/"+strings.ToLower(id), c.pass, &out); err != nil {
		return "", err
	}
	if out.Value == nil {
		return "", ErrAddress
	}
	if *out.Value == "" {
		return "", nil
	}
	text, err := c.keys.read(*out.Value)
	if err != nil || !utf8.Valid(text) {
		return "", ErrUnfit
	}
	return string(text), nil
}

func bearer(pass string) func(*http.Request) {
	return func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+pass)
		r.Header.Set("Accept", "application/json")
	}
}
