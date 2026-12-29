package update

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/lang"
)

var errNoLanguage = &core.Error{Code: "language_not_fetched", Status: http.StatusBadGateway, Message: core.T(
	"This language could not be downloaded. Nothing has changed; please try again later.",
	"Bu dil indirilemedi. Hiçbir şey değişmedi, lütfen daha sonra yeniden deneyin.")}

// Languages fetches the languages that are not part of the program, from where the program itself comes from.
type Languages struct {
	src *source
	ref string
	mu  sync.Mutex // one at a time

	// Used tells which languages people chose. After a move to another machine their files are not there yet.
	Used func(ctx context.Context) []string
}

// NewLanguages needs the running version, whose files these are. The other two are as in Options.
func NewLanguages(version, api string, tokens func(context.Context) []string) *Languages {
	if _, ok := parse(version); !ok {
		version = "main"
	}
	return &Languages{src: newSource(api, tokens), ref: version}
}

// Routes implements httpx.Module.
func (l *Languages) Routes(_, api *gin.RouterGroup) {
	api.POST("/languages/:code", l.post)
}

func (l *Languages) post(c *gin.Context) {
	code := c.Param("code")
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Minute)
	defer cancel()
	if err := l.fetch(ctx, code); err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, nil)
}

// fetch does nothing when the language is here as this version needs it.
func (l *Languages) fetch(ctx context.Context, code string) error {
	known := false
	for _, o := range lang.Offers() {
		known = known || o.Code == code
	}
	if !known {
		return core.ErrNotFound
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, current := lang.Here(code); current {
		return nil
	}
	tokens := []string{""}
	if l.src.tokens != nil {
		tokens = append(tokens, l.src.tokens(ctx)...) // only a repository that is private needs one
	}
	var last error
	for _, token := range tokens {
		raw, err := l.read(ctx, code, token)
		if err == nil {
			err = lang.Add(code, raw)
		}
		if err == nil {
			return nil
		}
		last = err
	}
	return errNoLanguage.With(last)
}

func (l *Languages) read(ctx context.Context, code, token string) ([]byte, error) {
	res, err := l.src.get(ctx, l.src.api+"/contents/"+lang.Folder+"/"+url.PathEscape(code)+".json?ref="+url.QueryEscape(l.ref), "application/vnd.github.raw+json", token, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, lang.Most))
}

// Run brings the languages of an older version up to date, which stay in use until then, and those that people chose
// and that are not here.
func (l *Languages) Run(ctx context.Context) {
	for wait := 20 * time.Second; ; wait = 6 * time.Hour {
		var used, old []string
		if l.Used != nil && len(lang.Offers()) > 0 {
			used = l.Used(ctx)
		}
		for _, o := range lang.Offers() {
			if ok, current := lang.Here(o.Code); !current && (ok || slices.Contains(used, o.Code)) {
				old = append(old, o.Code)
			}
		}
		if len(old) == 0 {
			return // until the next version there is nothing to do
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		for _, code := range old {
			if err := l.fetch(ctx, code); err != nil {
				slog.Warn("a language could not be brought up to date", "language", code, "err", err)
			}
		}
	}
}
