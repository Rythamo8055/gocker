package backup

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/s3"
)

const (
	davScheme = "davs://"
	davHalf   = ".unfinished" // Nextcloud keeps .part for itself and refuses such names
)

// dav is a folder that is reached over WebDAV: Nextcloud, ownCloud, a network storage, a rented storage box.
type dav struct {
	base           *url.URL
	user, password string
	client         *http.Client
}

var (
	errNoDAV = core.Bad("endpoint", "storage_no_files", core.T(
		"There are no files over WebDAV at this address. Copy the whole address from the settings of the storage; in Nextcloud it stands under Files → Settings.",
		"Bu adreste WebDAV ile dosya sunulmuyor. Adresin tamamını depolamanın ayarlarından kopyalayın; Nextcloud'da Dosyalar → Ayarlar altında yazar."))
	errStorageFull = core.Unavailable("storage_full", core.T(
		"The storage is full. Make room there, or keep fewer copies.",
		"Depolama dolu. Orada yer açın ya da daha az kopya saklayın."))
	errTooLarge = core.Unavailable("storage_too_large", core.T(
		"The storage does not take files as large as this one. Its web server has a limit for that; raise it there.",
		"Depolama bu kadar büyük dosyaları almıyor. Web sunucusunda bunun için bir sınır var; onu orada yükseltin."))
	errCutShort = core.Unavailable("storage_cut_short", core.T(
		"The storage kept only a part of the file. Gocker sends it again.",
		"Depolama dosyanın yalnızca bir parçasını sakladı. Gocker onu yeniden gönderir."))
)

func newDAV(at *url.URL, user, password, print string) *dav {
	base := *at
	base.Scheme = "https"
	return &dav{&base, user, password, &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second, Control: httpx.NotHidden}).DialContext,
			TLSClientConfig:       trust(at.Hostname(), print),
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 5 * time.Minute, // some put a large file together before they answer
			IdleConnTimeout:       30 * time.Second,
			ForceAttemptHTTP2:     true,
			DisableCompression:    true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, // the password stays with this address
	}}
}

func (d *dav) at(key string) *url.URL { return d.base.JoinPath(key) }

// ask makes one request. Whoever gets an answer without an error closes it.
func (d *dav) ask(ctx context.Context, method, key string, header map[string]string, size int64, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, d.at(key).String(), body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(d.user, d.password)
	req.Header.Set("User-Agent", "gocker")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	if body != nil {
		req.ContentLength = size
	}
	res, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return res, nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	_ = res.Body.Close()
	why := &s3.Error{Status: res.StatusCode, Code: strconv.Itoa(res.StatusCode), Message: method + ": " + res.Status}
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return nil, errBoxLogin.With(why)
	case http.StatusForbidden:
		return nil, errBoxFiles.With(why)
	case http.StatusNotFound, http.StatusGone:
		why.Code = "NoSuchKey"
	case http.StatusRequestEntityTooLarge:
		return nil, errTooLarge.With(why)
	case http.StatusInsufficientStorage:
		return nil, errStorageFull.With(why)
	case http.StatusMovedPermanently, http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return nil, errNoDAV.With(why)
	}
	return nil, why
}

// do is ask for an answer that nobody reads.
func (d *dav) do(ctx context.Context, method, key string, header map[string]string, size int64, body io.Reader) error {
	res, err := d.ask(ctx, method, key, header, size, body)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	return res.Body.Close()
}

// davFile is what a storage says about one file or folder.
type davFile struct {
	Href  string `xml:"href"`
	Parts []struct {
		Prop struct {
			Size     string `xml:"getcontentlength"`
			Modified string `xml:"getlastmodified"`
			Type     struct {
				Folder *struct{} `xml:"collection"`
			} `xml:"resourcetype"`
		} `xml:"prop"`
	} `xml:"propstat"`
}

const davQuestion = `<?xml version="1.0" encoding="utf-8"?><propfind xmlns="DAV:"><prop><getcontentlength/><getlastmodified/><resourcetype/></prop></propfind>`

func (d *dav) look(ctx context.Context, key, depth string) ([]davFile, error) {
	res, err := d.ask(ctx, "PROPFIND", key, map[string]string{"Depth": depth, "Content-Type": "application/xml"}, int64(len(davQuestion)), strings.NewReader(davQuestion))
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusMultiStatus {
		return nil, errNoDAV
	}
	var all struct {
		Files []davFile `xml:"response"`
	}
	if err := xml.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&all); err != nil {
		return nil, errNoDAV.With(err)
	}
	return all.Files, nil
}

// file returns the size of a file and when it was changed; ok is false for a folder.
func (f davFile) file() (size int64, at time.Time, ok bool) {
	size = -1
	for _, p := range f.Parts {
		if p.Prop.Type.Folder != nil {
			return 0, at, false
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(p.Prop.Size), 10, 64); err == nil {
			size = n
		}
		if t, err := http.ParseTime(p.Prop.Modified); err == nil {
			at = t
		}
	}
	return size, at, size >= 0
}

// Put sends a file under another name first, so half a copy never looks like a whole one.
func (d *dav) Put(ctx context.Context, key string, size int64, part func(off, n int64) io.Reader) error {
	dir := ""
	for name := range strings.SplitSeq(path.Dir(key), "/") {
		if dir = path.Join(dir, name); dir == "." {
			break
		}
		if err := d.do(ctx, "MKCOL", dir+"/", nil, 0, nil); err != nil { // mostly because it is there already
			if _, there := d.look(ctx, dir+"/", "0"); there != nil {
				return err
			}
		}
	}
	tmp := key + davHalf
	if err := d.do(ctx, http.MethodPut, tmp, map[string]string{"Content-Type": "application/octet-stream"}, size, part(0, size)); err != nil {
		if s3.Code(err) == "NoSuchKey" {
			return errNoDAV.With(err)
		}
		return err
	}
	if n, err := d.Size(ctx, tmp); err != nil {
		return err
	} else if n != size {
		return errCutShort.With(fmt.Errorf("%d of %d bytes", n, size))
	}
	return d.do(ctx, "MOVE", tmp, map[string]string{"Destination": d.at(key).String(), "Overwrite": "T"}, 0, nil)
}

func (d *dav) Tidy(ctx context.Context, key string) { _ = d.Delete(ctx, key+davHalf) }

func (d *dav) Get(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	res, err := d.ask(ctx, http.MethodGet, key, nil, 0, nil)
	if err != nil {
		return nil, 0, err
	}
	return res.Body, res.ContentLength, nil
}

func (d *dav) Size(ctx context.Context, key string) (int64, error) {
	all, err := d.look(ctx, key, "0")
	if err != nil {
		return 0, err
	}
	for _, f := range all {
		if size, _, ok := f.file(); ok {
			return size, nil
		}
	}
	return 0, &s3.Error{Status: http.StatusNotFound, Code: "NoSuchKey", Message: "no file with this name"}
}

func (d *dav) Delete(ctx context.Context, key string) error {
	if err := d.do(ctx, http.MethodDelete, key, nil, 0, nil); err != nil && s3.Code(err) != "NoSuchKey" {
		return err
	}
	return nil
}

func (d *dav) List(ctx context.Context, prefix string, limit int) ([]s3.Object, error) {
	all, err := d.look(ctx, prefix, "1")
	if s3.Code(err) == "NoSuchKey" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []s3.Object
	for _, f := range all {
		size, at, ok := f.file()
		u, err := url.Parse(strings.TrimSpace(f.Href)) // a whole address or only the path
		if !ok || err != nil || len(out) == limit {
			continue
		}
		name := path.Base(u.Path)
		if name == "." || name == ".." || name == "/" {
			continue
		}
		out = append(out, s3.Object{Key: prefix + name, Size: size, Modified: at})
	}
	return out, nil
}
