package fakedocker

import (
	"fmt"
	"strings"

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

func probeLines(rc int) string {
	var lines []string
	for i := 1; i <= 4; i++ {
		lines = append(lines, fmt.Sprintf("probe=%d rc=%d", i, rc))
	}
	return strings.Join(lines, "\n")
}
