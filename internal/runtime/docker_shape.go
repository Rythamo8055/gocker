package runtime

import (
	"context"
	"net/http"
	"path"

	"github.com/boracomet/gocker/internal/core"
)

// Shape is what somebody has to know about an image to start it without Gocker.
type Shape struct {
	Home     string        // the folder it runs in
	Platform string        // such as linux/arm64
	Kept     []core.Volume // storage the image asks for by itself, where the app has none
}

// Shape looks at an image that is on this engine.
func (d *Docker) Shape(ctx context.Context, artifact string, volumes []core.Volume) (Shape, error) {
	if !imagePattern.MatchString(artifact) {
		return Shape{}, errArtifactMissing
	}
	e, _, err := d.connect(ctx)
	if err != nil {
		return Shape{}, err
	}
	i, err := e.image(ctx, artifact)
	if hasStatus(err, http.StatusNotFound) {
		return Shape{}, errArtifactMissing.With(err)
	}
	if err != nil {
		return Shape{}, d.engineError(err)
	}
	s := Shape{Home: path.Join("/", i.Config.WorkingDir), Platform: i.Os + "/" + i.Architecture}
	for _, f := range i.dataFolders(volumes) {
		s.Kept = append(s.Kept, core.Volume{Name: autoVolume(f), Path: f})
	}
	return s, nil
}
