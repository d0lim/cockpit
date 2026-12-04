package fakedocker

import (
	"github.com/d0lim/cockpit/internal/compose"
)

func (f *Fake) builder(verb string) compose.Result {
	if verb == "buildx" {
		return out("Name:          default\nDriver:        docker")
	}
	if f.ClassicStore {
		return out(`[["Backing Filesystem","extfs"],["Supports d_type","true"]]`)
	}
	return out(`[["driver-type","io.containerd.snapshotter.v1"]]`)
}
