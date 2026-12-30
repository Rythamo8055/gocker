package backup

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/s3"
)

const ftpsScheme = "ftps://"

// ftps is a folder that is reached over FTP inside TLS (RFC 4217). FTP without TLS shows the password to everybody on
// the way and is not offered. As with SSH, every question is a connection of its own.
type ftps struct {
	addr, host, user, password string
	print                      string // the fingerprint that somebody has looked at, "" when an authority vouches for it
}

// ftpConn is one conversation. Files travel over further connections to the same computer.
type ftpConn struct {
	*textproto.Conn
	raw  net.Conn
	tls  *tls.Config
	addr string // where the computer is, without a port
}

var errNoTLS = core.Bad("endpoint", "storage_no_tls", core.T(
	"This computer offers FTP without encryption only, and that would show your password to everybody on the way. Turn on TLS there, or use SFTP.",
	"Bu bilgisayar yalnızca şifresiz FTP sunuyor; parolanızı yoldaki herkes görürdü. Orada TLS'i açın ya da SFTP kullanın."))

// dialFTPS connects and goes over to TLS before anything else is said.
func dialFTPS(ctx context.Context, addr string, conf *tls.Config) (*ftpConn, error) {
	conn, err := (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second, Control: httpx.NotHidden}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	// Files travel over connections of their own, and many servers want to see that those belong to this one.
	conf.ClientSessionCache = tls.NewLRUClientSessionCache(4)
	c := &ftpConn{raw: conn, tls: conf}
	c.addr, _, _ = net.SplitHostPort(conn.RemoteAddr().String())
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second)) // something else than FTP may listen there
	fail := func(err error) (*ftpConn, error) { _ = conn.Close(); return nil, err }
	_, port, _ := net.SplitHostPort(addr)
	if port != "990" { // there it is TLS from the first byte on
		plain := textproto.NewConn(conn)
		if _, _, err := plain.ReadResponse(220); err != nil {
			return fail(err)
		}
		if err := plain.PrintfLine("AUTH TLS"); err != nil {
			return fail(err)
		}
		if _, _, err := plain.ReadResponse(234); err != nil {
			return fail(errNoTLS.With(err))
		}
		if plain.R.Buffered() > 0 { // said before the encryption, by whomever
			return fail(errors.New("words between AUTH and TLS"))
		}
	}
	safe := tls.Client(conn, conf)
	if err := safe.HandshakeContext(ctx); err != nil {
		return fail(err)
	}
	c.raw, c.Conn = safe, textproto.NewConn(safe)
	if port == "990" {
		if _, _, err := c.ReadResponse(220); err != nil {
			return fail(err)
		}
	}
	_ = conn.SetDeadline(time.Time{})
	return c, nil
}

// say sends a command and reads the answer, which has to begin with the digits of want.
func (c *ftpConn) say(want int, format string, args ...any) (string, error) {
	if err := c.PrintfLine(format, args...); err != nil {
		return "", err
	}
	_ = c.raw.SetReadDeadline(time.Now().Add(2 * time.Minute))
	defer func() { _ = c.raw.SetReadDeadline(time.Time{}) }()
	_, text, err := c.ReadResponse(want)
	if err != nil {
		verb, _, _ := strings.Cut(fmt.Sprintf(format, args...), " ") // without what follows: it may be the password
		err = fmt.Errorf("%s: %w", verb, err)
	}
	return text, err
}

// open signs in.
func (f *ftps) open(ctx context.Context) (*ftpConn, func(), error) {
	c, err := dialFTPS(ctx, f.addr, trust(f.host, f.print))
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.raw.Close() })
	done := func() {
		if stop() {
			_ = c.raw.SetDeadline(time.Now().Add(2 * time.Second))
			_, _ = c.say(2, "QUIT")
		}
		_ = c.Close()
	}
	login := func() error {
		if err := c.PrintfLine("USER %s", f.user); err != nil {
			return err
		}
		code, _, err := c.ReadResponse(0)
		if err != nil {
			return err
		}
		if code == 331 {
			_, err = c.say(230, "PASS %s", f.password)
		} else if code != 230 && code != 232 {
			err = &textproto.Error{Code: 530, Msg: "USER refused"}
		}
		var no *textproto.Error
		if errors.As(err, &no) && no.Code >= 500 {
			return errBoxLogin.With(&textproto.Error{Code: no.Code, Msg: "sign-in refused"})
		}
		return err
	}
	err = login()
	for _, line := range []string{"PBSZ 0", "PROT P", "TYPE I"} {
		if err == nil {
			_, err = c.say(2, "%s", line)
		}
	}
	if err != nil {
		done()
		return nil, nil, err
	}
	return c, done, nil
}

// data begins a command that moves a file or a list over a connection of its own.
func (c *ftpConn) data(ctx context.Context, format string, args ...any) (*tls.Conn, error) {
	port := ""
	if text, err := c.say(229, "EPSV"); err == nil { // … (|||50123|)
		if p := strings.Split(text, "|"); len(p) == 5 {
			port = p[3]
		}
	} else if text, err := c.say(227, "PASV"); err != nil { // … (10,0,0,5,195,203); behind a router the address in it is wrong
		return nil, err
	} else if a, b := strings.LastIndex(text, "("), strings.LastIndex(text, ")"); a >= 0 && b > a {
		if n := strings.Split(text[a+1:b], ","); len(n) == 6 {
			hi, err1 := strconv.Atoi(n[4])
			lo, err2 := strconv.Atoi(n[5])
			if err1 == nil && err2 == nil {
				port = strconv.Itoa(hi<<8 | lo)
			}
		}
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return nil, errors.New("the storage did not say where to send files")
	}
	raw, err := (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second, Control: httpx.NotHidden}).DialContext(ctx, "tcp", net.JoinHostPort(c.addr, port))
	if err != nil {
		return nil, err
	}
	if _, err := c.say(1, format, args...); err != nil {
		_ = raw.Close()
		return nil, err
	}
	conn := tls.Client(raw, c.tls)
	hello, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := conn.HandshakeContext(hello); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return conn, nil
}

// end waits for the word that everything has arrived.
func (c *ftpConn) end() error {
	_ = c.raw.SetReadDeadline(time.Now().Add(5 * time.Minute))
	defer func() { _ = c.raw.SetReadDeadline(time.Time{}) }()
	_, _, err := c.ReadResponse(2)
	return err
}

// ftpSays turns the numbers of FTP into the words of a storage.
func ftpSays(err error) error {
	var known *core.Error
	var no *textproto.Error
	if errors.As(err, &known) || !errors.As(err, &no) {
		return err
	}
	switch no.Code {
	case 530, 532:
		return errBoxLogin.With(err)
	case 452, 552:
		return errStorageFull.With(err)
	case 550, 553:
		return errBoxFiles.With(err)
	}
	return core.Unavailable("storage_failed", core.Tf("The storage refused this: %s", "Depolama bunu reddetti: %s", strconv.Itoa(no.Code)+" "+no.Msg)).With(err)
}

func isFTP(err error, codes ...int) bool {
	var no *textproto.Error
	if errors.As(err, &no) {
		for _, c := range codes {
			if no.Code == c {
				return true
			}
		}
	}
	return false
}

func (c *ftpConn) size(key string) (int64, error) {
	text, err := c.say(213, "SIZE %s", key)
	if isFTP(err, 550) {
		return 0, &s3.Error{Status: http.StatusNotFound, Code: "NoSuchKey", Message: err.Error()}
	}
	if err != nil {
		return 0, ftpSays(err)
	}
	return strconv.ParseInt(strings.TrimSpace(text), 10, 64)
}

// Put sends a file under another name first, so half a copy never looks like a whole one.
func (f *ftps) Put(ctx context.Context, key string, size int64, part func(off, n int64) io.Reader) error {
	c, done, err := f.open(ctx)
	if err != nil {
		return ftpSays(err)
	}
	defer done()
	dir := ""
	for name := range strings.SplitSeq(path.Dir(key), "/") {
		if dir = path.Join(dir, name); dir == "." {
			break
		}
		if _, err := c.say(257, "MKD %s", dir); err != nil && !isFTP(err, 521, 550, 553) { // mostly there already; if not, the file says so
			return ftpSays(err)
		}
	}
	tmp := key + unfinishedEnd
	to, err := c.data(ctx, "STOR %s", tmp)
	if err != nil {
		return ftpSays(err)
	}
	stop := context.AfterFunc(ctx, func() { _ = to.NetConn().Close() })
	_, err = io.Copy(to, part(0, size))
	stop()
	if err == nil {
		// Closed at once, what the other side has said meanwhile would make the end of the file get lost.
		if err = to.CloseWrite(); err == nil {
			if t, ok := to.NetConn().(*net.TCPConn); ok {
				_ = t.CloseWrite()
			}
			_ = to.SetReadDeadline(time.Now().Add(time.Minute))
			_, _ = io.Copy(io.Discard, to)
		}
	}
	_ = to.NetConn().Close()
	if said := c.end(); said != nil {
		return ftpSays(said) // it knows better why
	}
	if err != nil {
		return err
	}
	if n, err := c.size(tmp); err != nil {
		return err
	} else if n != size {
		return errCutShort.With(fmt.Errorf("%d of %d bytes", n, size))
	}
	for try := 0; ; try++ {
		if _, err = c.say(350, "RNFR %s", tmp); err == nil {
			_, err = c.say(250, "RNTO %s", key)
		}
		if err == nil || try > 0 {
			return ftpSays(err)
		}
		_, _ = c.say(250, "DELE %s", key) // some do not put a file in the place of another one
	}
}

func (f *ftps) Tidy(ctx context.Context, key string) { _ = f.Delete(ctx, key+unfinishedEnd) }

func (f *ftps) Get(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	c, done, err := f.open(ctx)
	if err != nil {
		return nil, 0, ftpSays(err)
	}
	size, err := c.size(key)
	if err == nil {
		var from *tls.Conn
		if from, err = c.data(ctx, "RETR %s", key); err == nil {
			stop := context.AfterFunc(ctx, func() { _ = from.NetConn().Close() })
			return &boxFile{from, func() { stop(); done() }}, size, nil
		}
		err = ftpSays(err)
	}
	done()
	return nil, 0, err
}

func (f *ftps) Size(ctx context.Context, key string) (int64, error) {
	c, done, err := f.open(ctx)
	if err != nil {
		return 0, ftpSays(err)
	}
	defer done()
	return c.size(key)
}

func (f *ftps) Delete(ctx context.Context, key string) error {
	c, done, err := f.open(ctx)
	if err != nil {
		return ftpSays(err)
	}
	defer done()
	if _, err := c.say(250, "DELE %s", key); err != nil {
		if _, there := c.size(key); s3.Code(there) == "NoSuchKey" {
			return nil
		}
		return ftpSays(err)
	}
	return nil
}

func (f *ftps) List(ctx context.Context, prefix string, limit int) ([]s3.Object, error) {
	c, done, err := f.open(ctx)
	if err != nil {
		return nil, ftpSays(err)
	}
	defer done()
	if dir := strings.TrimSuffix(prefix, "/"); dir != "" {
		if _, err := c.say(250, "CWD %s", dir); isFTP(err, 550) {
			return nil, nil
		} else if err != nil {
			return nil, ftpSays(err)
		}
	}
	lines, err := c.list(ctx, "MLSD")
	if err == nil {
		var out []s3.Object
		for _, l := range lines { // type=file;size=12;modify=20261230120000; name
			facts, name, _ := strings.Cut(l, " ")
			o, file := s3.Object{Key: prefix + name}, false
			for fact := range strings.SplitSeq(facts, ";") {
				k, v, _ := strings.Cut(fact, "=")
				switch strings.ToLower(k) {
				case "type":
					file = strings.EqualFold(v, "file")
				case "size":
					o.Size, _ = strconv.ParseInt(v, 10, 64)
				case "modify":
					o.Modified = ftpTime(v)
				}
			}
			if file && len(out) < limit {
				out = append(out, o)
			}
		}
		return out, nil
	}
	if !isFTP(err, 500, 501, 502, 504) {
		return nil, ftpSays(err)
	}
	lines, err = c.list(ctx, "NLST") // older ones only tell the names
	if isFTP(err, 450, 550) {
		return nil, nil // that is how they say "empty"
	}
	if err != nil {
		return nil, ftpSays(err)
	}
	var out []s3.Object
	for _, name := range lines {
		name = path.Base(name)
		size, err := c.size(name)
		if err != nil || len(out) == limit { // a folder
			continue
		}
		o := s3.Object{Key: prefix + name, Size: size}
		if text, err := c.say(213, "MDTM %s", name); err == nil {
			o.Modified = ftpTime(text)
		}
		out = append(out, o)
	}
	return out, nil
}

func ftpTime(s string) time.Time {
	s, _, _ = strings.Cut(strings.TrimSpace(s), ".")
	t, _ := time.Parse("20060102150405", s)
	return t
}

func (c *ftpConn) list(ctx context.Context, cmd string) ([]string, error) {
	from, err := c.data(ctx, "%s", cmd)
	if err != nil {
		return nil, err
	}
	_ = from.SetDeadline(time.Now().Add(2 * time.Minute))
	var out []string
	in := bufio.NewScanner(io.LimitReader(from, 32<<20))
	for in.Scan() {
		if l := strings.TrimRight(in.Text(), "\r"); l != "" {
			out = append(out, l)
		}
	}
	_ = from.Close()
	return out, errors.Join(in.Err(), c.end())
}
