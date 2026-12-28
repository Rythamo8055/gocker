package core

import (
	"context"
	"io"
)

// Image is what a container of an app was made from.
type Image struct {
	Container string // to open files in it
	Name      string // as somebody wrote it, without the digest; "" when Gocker built it
	Service   string // of an app of several containers
}

// Opener is a Driver that can open the images of a version that does not run yet.
type Opener interface {
	Imager
	// Look makes containers that never start. done removes them.
	Look(ctx context.Context, s InstanceSpec) (images []Image, done func(), err error)
}

// Imager is a Driver whose instances are made from images.
type Imager interface {
	// Images tells which images an instance runs from, each of them once.
	Images(ctx context.Context, id string) ([]Image, error)
	// ReadFile opens a file in one of the containers, or a folder as a tar archive. It works for stopped ones too.
	ReadFile(ctx context.Context, container, path string) (File, io.ReadCloser, error)
}
