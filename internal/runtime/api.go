package runtime

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
)

type api struct{ drivers *core.Drivers }

// NewAPI serves GET /drivers: what this machine can run apps with. Everybody who is signed in may see it.
func NewAPI(drivers *core.Drivers) httpx.Module { return api{drivers} }

func (a api) Routes(_, api *gin.RouterGroup) {
	api.GET("/drivers", a.list)
	api.POST("/drivers/clean", httpx.Need(core.CapAll), a.clean)
	api.GET("/drivers/others", httpx.Need(core.CapAll), a.others)
}

// others lists the containers this panel did not make, on this machine or on a server.
func (a api) others(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	d, ok := a.drivers.Get(core.Place(core.DriverDocker, c.Query("server"))).(interface {
		Bystanders(ctx context.Context) ([]core.Bystander, error)
	})
	if !ok {
		httpx.Fail(c, core.ErrNotFound)
		return
	}
	items, err := d.Bystanders(ctx)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items})
}

// clean deletes what builds left behind, on this machine or on a server.
func (a api) clean(c *gin.Context) {
	var in struct {
		ServerID string `json:"serverId"`
	}
	if !httpx.Bind(c, &in) {
		return
	}
	d, ok := a.drivers.Get(core.Place(core.DriverDocker, in.ServerID)).(interface {
		PruneBuilds(ctx context.Context) (uint64, error)
	})
	if !ok {
		httpx.Fail(c, core.ErrNotFound)
		return
	}
	freed, err := d.PruneBuilds(c.Request.Context())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"freed": freed})
}

func (a api) list(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	items, all := []core.DriverStatus{}, a.drivers.All()
	for _, place := range slices.Sorted(maps.Keys(all)) { // docker, then process; servers have a page of their own
		if core.ServerOf(place) == "" {
			items = append(items, all[place].Status(ctx))
		}
	}
	httpx.OK(c, gin.H{"items": items})
}
