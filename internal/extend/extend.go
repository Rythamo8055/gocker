// Package extend holds the extensions: parts of Gocker that most people do not need. Each one is off until somebody
// turns it on, and does nothing at all while it is off.
package extend

import (
	"context"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shirou/gopsutil/v4/disk"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/gitsrc"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/store"
)

type Options struct {
	Store   *store.Store
	Audit   core.Auditor
	Notify  core.Notifier
	Git     *gitsrc.Service
	DataDir string
	Confirm gin.HandlerFunc
}

// Service implements httpx.Module.
type Service struct {
	o    Options
	st   *store.Store
	now  func() time.Time
	free func(folder string) (bytes uint64, err error)
	wake chan struct{} // the settings have changed, or somebody wants a copy now

	saving sync.Mutex // one change of the settings at a time

	mu     sync.Mutex
	held   map[string]bool // copies that are being written, read or deleted
	soon   map[string]bool // copies that somebody wants now
	doing  string          // the one that is being brought up to date
	cancel context.CancelFunc
}

func New(o Options) *Service {
	return &Service{o: o, st: o.Store, now: time.Now, wake: make(chan struct{}, 1), held: map[string]bool{}, soon: map[string]bool{}, free: func(folder string) (uint64, error) {
		u, err := disk.Usage(folder)
		if err != nil {
			return 0, err
		}
		return u.Free, nil
	}}
}

// Routes implements httpx.Module. A copy holds all the code of a repository and is written to any folder of the
// machine, so this is only for people who may do everything.
func (s *Service) Routes(_, api *gin.RouterGroup) {
	g := api.Group("/extensions", httpx.Need(core.CapAll))
	g.GET("", s.list)
	g.GET("/repos", s.getRepos)
	g.PUT("/repos", s.putRepos)
	g.POST("/repos/run", s.runRepos)
	g.GET("/repos/copies/:id/download", s.o.Confirm, s.downloadRepo)
	g.DELETE("/repos/copies/:id", s.o.Confirm, s.deleteRepo)
}

func (s *Service) list(c *gin.Context) {
	set, err := s.repoSettings(c.Request.Context())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": []gin.H{{"id": "repos", "on": set.On}}})
}
