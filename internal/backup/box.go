package backup

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/s3"
	"github.com/boracomet/gocker/internal/sftp"
)

// depot is where copies lie: a bucket, or a folder on another computer.
type depot interface {
	Put(ctx context.Context, key string, size int64, part func(off, n int64) io.Reader) error
	Get(ctx context.Context, key string) (io.ReadCloser, int64, error)
	Size(ctx context.Context, key string) (int64, error)
	Delete(ctx context.Context, key string) error
	List(ctx context.Context, prefix string, limit int) ([]s3.Object, error)
	Tidy(ctx context.Context, key string) // removes what a copy that never got there has left
}

const sftpScheme = "sftp://"

// box is a folder that is reached through SSH: a network storage at home, a rented storage box, another server. Every
// question is a connection of its own, because hours lie between them.
type box struct {
	addr, user, password string
	hostKey              string // the fingerprint that somebody has looked at
}

// One order for everybody, so a computer with several keys always shows the same one.
var boxKeys = []string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}

var (
	errSeen     = errors.New("the key was seen")
	errOtherKey = core.Bad("endpoint", "storage_changed", core.T(
		"The storage identifies itself differently than when it was connected. If nobody set it up again, somebody may be in between, so nothing is sent. Otherwise open its settings and connect it again.",
		"Depolama, bağlandığı zamankinden farklı bir kimlik gösteriyor. Kimse onu yeniden kurmadıysa araya biri girmiş olabilir, bu yüzden hiçbir şey gönderilmiyor. Kurulduysa ayarlarını açıp yeniden bağlayın."))
	errBoxLogin = core.Bad("accessKey", "storage_keys", core.T(
		"The storage does not accept this user name with this password or key.",
		"Depolama bu kullanıcı adını bu parola ya da anahtarla kabul etmiyor."))
	errBoxFiles = core.Bad("folder", "storage_denied", core.T(
		"This account may not write in this folder. Choose another folder, or allow it there.",
		"Bu hesap bu klasöre yazamıyor. Başka bir klasör seçin ya da orada izin verin."))
)

// isKey tells that somebody signs in with a private key and not with a password.
func isKey(secret string) bool { return strings.HasPrefix(secret, "-----BEGIN ") }

// wholeKey puts the lines of a key back, which a password field in a browser takes away.
func wholeKey(secret string) []byte {
	head, rest, ok := strings.Cut(strings.TrimPrefix(secret, "-----BEGIN "), "-----")
	body, _, ended := strings.Cut(rest, "-----END ")
	if !ok || !ended {
		return []byte(secret)
	}
	body = strings.Join(strings.Fields(body), "")
	out := "-----BEGIN " + head + "-----\n"
	for len(body) > 64 {
		out, body = out+body[:64]+"\n", body[64:]
	}
	return []byte(out + body + "\n-----END " + head + "-----\n")
}

func readKey(secret string) (ssh.Signer, error) {
	key, err := ssh.ParsePrivateKey(wholeKey(secret))
	var locked *ssh.PassphraseMissingError
	switch {
	case errors.As(err, &locked), err != nil && strings.Contains(secret, "ENCRYPTED"):
		return nil, core.Bad("secret", "key_locked", core.T(
			"This key is protected with a passphrase, and Gocker has to use it at night, when nobody can type one. Make a key of its own for the backups, without a passphrase.",
			"Bu anahtar bir parolayla korunuyor; Gocker onu gece, parolayı yazacak kimse yokken kullanacak. Yedekler için parolasız, ayrı bir anahtar oluşturun."))
	case err != nil:
		return nil, core.Bad("secret", "bad_key", core.T(
			"This is not a whole private key. Copy all of the file, with its first and its last line.",
			"Bu tam bir özel anahtar değil. Dosyanın tamamını, ilk ve son satırıyla birlikte kopyalayın.")).With(err)
	}
	return key, nil
}

func (b *box) dial(ctx context.Context, check ssh.HostKeyCallback) (*ssh.Client, error) {
	conn, err := (&net.Dialer{Timeout: 15 * time.Second, Control: httpx.NotHidden}).DialContext(ctx, "tcp", b.addr)
	if err != nil {
		return nil, err
	}
	hello, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	stop := context.AfterFunc(hello, func() { _ = conn.Close() }) // something else than SSH may listen there
	answers := func(_, _ string, questions []string, _ []bool) ([]string, error) {
		out := make([]string, len(questions))
		for i := range out {
			out[i] = b.password
		}
		return out, nil
	}
	auth := []ssh.AuthMethod{ssh.Password(b.password), ssh.KeyboardInteractive(answers)}
	if isKey(b.password) {
		key, err := readKey(b.password)
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		auth = []ssh.AuthMethod{ssh.PublicKeys(key)}
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, b.addr, &ssh.ClientConfig{
		User: b.user, Auth: auth,
		HostKeyCallback: check, HostKeyAlgorithms: boxKeys, ClientVersion: "SSH-2.0-Gocker",
	})
	if !stop() && err == nil {
		err = hello.Err()
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return ssh.NewClient(c, chans, reqs), nil
}

// lookAtKey returns the fingerprint of the computer at an address. No password is sent.
func lookAtKey(ctx context.Context, addr string) (string, error) {
	var seen string
	_, err := (&box{addr: addr, user: "gocker"}).dial(ctx, func(_ string, _ net.Addr, k ssh.PublicKey) error {
		seen = ssh.FingerprintSHA256(k)
		return errSeen
	})
	if seen != "" {
		err = nil
	}
	return seen, err
}

// open signs in and begins the conversation about files, which ends with done.
func (b *box) open(ctx context.Context) (*sftp.Client, func(), error) {
	conn, err := b.dial(ctx, func(_ string, _ net.Addr, k ssh.PublicKey) error {
		if ssh.FingerprintSHA256(k) != b.hostKey {
			return errOtherKey
		}
		return nil
	})
	if err != nil {
		if strings.Contains(err.Error(), "unable to authenticate") {
			err = errBoxLogin.With(err)
		}
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	hangUp := func() { stop(); _ = conn.Close() }
	c, err := b.files(ctx, conn)
	if err != nil {
		hangUp()
		return nil, nil, err
	}
	return c, func() { _ = c.Close(); hangUp() }, nil
}

func (b *box) files(ctx context.Context, conn *ssh.Client) (*sftp.Client, error) {
	se, err := conn.NewSession()
	if err != nil {
		return nil, err
	}
	in, err := se.StdoutPipe()
	if err != nil {
		return nil, err
	}
	out, err := se.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := se.RequestSubsystem("sftp"); err != nil {
		return nil, core.Bad("endpoint", "storage_no_files", core.T(
			"This computer answers, but does not offer files over SFTP. Turn SFTP on there.",
			"Bu bilgisayar yanıt veriyor ama SFTP ile dosya sunmuyor. Orada SFTP'yi açın.")).With(err)
	}
	return sftp.New(ctx, in, out, func() { _ = se.Close() })
}

// told turns what the other computer says into the words of a storage.
func told(err error) error {
	var said *sftp.Error
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return &s3.Error{Status: http.StatusNotFound, Code: "NoSuchKey", Message: err.Error()}
	case errors.Is(err, fs.ErrPermission):
		return errBoxFiles.With(err)
	case errors.As(err, &said):
		return core.Unavailable("storage_failed", core.Tf("The storage refused this: %s", "Depolama bunu reddetti: %s", said.Text)).With(err)
	}
	return err
}

const unfinishedEnd = ".part"

// Put sends a file under another name first, so half a copy never looks like a whole one.
func (b *box) Put(ctx context.Context, key string, size int64, part func(off, n int64) io.Reader) error {
	c, done, err := b.open(ctx)
	if err != nil {
		return err
	}
	defer done()
	dir := ""
	for name := range strings.SplitSeq(path.Dir(key), "/") {
		if dir = path.Join(dir, name); dir == "." {
			break
		}
		if err := c.Mkdir(ctx, dir); err != nil && !errors.Is(err, fs.ErrExist) {
			return told(err)
		}
	}
	tmp := key + unfinishedEnd
	if err := c.Remove(ctx, tmp); err != nil && !errors.Is(err, fs.ErrNotExist) { // of an earlier try
		return told(err)
	}
	w, err := c.Create(ctx, tmp)
	if err != nil {
		return told(err)
	}
	_, err = io.Copy(w, part(0, size))
	if err = errors.Join(err, w.Close()); err == nil {
		err = c.Rename(ctx, tmp, key, true)
	}
	return told(err)
}

func (b *box) Tidy(ctx context.Context, key string) { _ = b.Delete(ctx, key+unfinishedEnd) }

func (b *box) Get(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	c, done, err := b.open(ctx)
	if err != nil {
		return nil, 0, err
	}
	f, err := c.Look(ctx, key, true)
	if err == nil {
		var r io.ReadCloser
		if r, err = c.Open(ctx, key); err == nil {
			return &boxFile{r, done}, f.Size, nil
		}
	}
	done()
	return nil, 0, told(err)
}

type boxFile struct {
	io.ReadCloser
	done func()
}

func (f *boxFile) Close() error {
	defer f.done()
	return f.ReadCloser.Close()
}

func (b *box) Size(ctx context.Context, key string) (int64, error) {
	c, done, err := b.open(ctx)
	if err != nil {
		return 0, err
	}
	defer done()
	f, err := c.Look(ctx, key, true)
	return f.Size, told(err)
}

func (b *box) Delete(ctx context.Context, key string) error {
	c, done, err := b.open(ctx)
	if err != nil {
		return err
	}
	defer done()
	if err := c.Remove(ctx, key); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return told(err)
	}
	return nil
}

func (b *box) List(ctx context.Context, prefix string, limit int) ([]s3.Object, error) {
	c, done, err := b.open(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	dir := path.Clean(prefix) // "." when there is no folder
	all, _, err := c.List(ctx, dir, limit)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, told(err)
	}
	var out []s3.Object
	for _, f := range all {
		if f.Kind == core.FileFile {
			out = append(out, s3.Object{Key: prefix + f.Name, Size: f.Size, Modified: time.UnixMilli(f.ChangedAt)})
		}
	}
	return out, nil
}
