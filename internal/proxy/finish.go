package proxy

import (
	"bytes"
	"compress/gzip"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/boracomet/gocker/internal/core"
)

// smallText is not worth packing: it fits into one packet as it is.
const smallText = 1 << 10

// finishing is what is done to the answers of an app before visitors get them, nil = nothing.
func finishing(r core.Route) func(*http.Response) error {
	if !r.NoIndex && !r.HSTS && !r.NoFrames && !r.Compress {
		return nil
	}
	return func(a *http.Response) error {
		if r.NoIndex { // asks search engines to leave the page out, whatever the app itself says
			a.Header.Set("X-Robots-Tag", "noindex, nofollow")
		}
		if r.HSTS && a.Header.Get("Strict-Transport-Security") == "" && a.Request.Header.Get("X-Forwarded-Proto") == "https" {
			a.Header.Set("Strict-Transport-Security", core.StayHTTPS)
		}
		if r.NoFrames && a.Header.Get("X-Frame-Options") == "" && !strings.Contains(strings.ToLower(strings.Join(a.Header.Values("Content-Security-Policy"), ";")), "frame-ancestors") {
			a.Header.Set("X-Frame-Options", core.OwnFrames)
		}
		if r.Compress {
			pack(a)
		}
		return nil
	}
}

// pack makes a text smaller on its way, when the browser understands that and the app has not done it already.
func pack(a *http.Response) {
	h := a.Header
	if a.StatusCode != http.StatusOK || a.Request.Method == http.MethodHead || h.Get("Content-Encoding") != "" || h.Get("Content-Range") != "" || len(a.Trailer) > 0 ||
		a.ContentLength >= 0 && a.ContentLength < smallText || !isText(h.Get("Content-Type")) || has(h, "Cache-Control", "no-transform") {
		return
	}
	if !has(h, "Vary", "Accept-Encoding") && !has(h, "Vary", "*") {
		h.Add("Vary", "Accept-Encoding") // a cache on the way has to keep both
	}
	if !takesGzip(a.Request.Header.Values("Accept-Encoding")) {
		return
	}
	h.Set("Content-Encoding", "gzip")
	h.Del("Content-Length")
	h.Del("Accept-Ranges")
	h.Del("Content-Md5")
	if tag := h.Get("Etag"); strings.HasPrefix(tag, `"`) { // the same page, but no longer the same bytes
		h.Set("Etag", "W/"+tag)
	}
	a.Body, a.ContentLength = &packer{from: a.Body, stream: a.ContentLength < 0}, -1
}

// isText tells what is worth it: pictures, films and archives are packed already. A stream of events must not wait.
func isText(kind string) bool {
	kind, _, err := mime.ParseMediaType(kind)
	if err != nil || kind == "text/event-stream" {
		return false
	}
	if strings.HasPrefix(kind, "text/") || strings.HasSuffix(kind, "+json") || strings.HasSuffix(kind, "+xml") {
		return true
	}
	return slices.Contains([]string{"application/json", "application/javascript", "application/x-javascript", "application/xml", "application/wasm",
		"application/manifest+json", "application/x-ndjson", "application/vnd.ms-fontobject", "font/ttf", "font/otf", "image/x-icon", "image/bmp"}, kind)
}

// has finds a word in a header that holds a list of them.
func has(h http.Header, name, word string) bool {
	for _, line := range h.Values(name) {
		for w := range strings.SplitSeq(line, ",") {
			if strings.EqualFold(strings.TrimSpace(w), word) {
				return true
			}
		}
	}
	return false
}

// takesGzip reads what a browser says about it, such as "gzip;q=0, *".
func takesGzip(accepts []string) bool {
	named, all := -1.0, 0.0
	for one := range strings.SplitSeq(strings.Join(accepts, ","), ",") {
		name, rest, _ := strings.Cut(one, ";")
		worth := 1.0
		if q, ok := strings.CutPrefix(strings.ToLower(strings.ReplaceAll(rest, " ", "")), "q="); ok {
			var err error
			if worth, err = strconv.ParseFloat(q, 64); err != nil {
				worth = 0
			}
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "gzip", "x-gzip":
			named = worth
		case "*":
			all = worth
		}
	}
	if named >= 0 {
		return named > 0
	}
	return all > 0
}

// packers are kept, because each of them takes most of a megabyte.
var packers = sync.Pool{New: func() any { w, _ := gzip.NewWriterLevel(nil, 5); return w }}

// packer packs a text while it is read.
type packer struct {
	from   io.ReadCloser
	stream bool // nobody knows how long it gets, so what is there goes out at once
	out    bytes.Buffer
	zip    *gzip.Writer
	in     []byte
	err    error // what comes after all of out
}

func (p *packer) Read(b []byte) (int, error) {
	for p.out.Len() == 0 {
		if p.err != nil {
			return 0, p.err
		}
		if p.zip == nil {
			p.zip, p.in = packers.Get().(*gzip.Writer), make([]byte, 16<<10)
			p.zip.Reset(&p.out)
		}
		n, err := p.from.Read(p.in)
		if n > 0 {
			_, _ = p.zip.Write(p.in[:n]) // a buffer takes everything
		}
		switch {
		case err == io.EOF:
			_ = p.zip.Close()
		case err == nil && n > 0 && p.stream:
			_ = p.zip.Flush()
		}
		p.err = err // one that is not the end leaves the text without its last part, so the browser notices
	}
	return p.out.Read(b)
}

func (p *packer) Close() error {
	if p.zip != nil {
		p.zip.Reset(nil)
		packers.Put(p.zip)
		p.zip = nil
	}
	if p.err == nil {
		p.err = http.ErrBodyReadAfterClose
	}
	return p.from.Close()
}
