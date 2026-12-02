package compose

import (
	"context"
	"strings"
)

const containerdSnapshotter = "io.containerd.snapshotter.v1"

func CacheExport(ctx context.Context, d Docker) (bool, string) {
	res, err := d.Run(ctx, Command{Args: []string{"buildx", "inspect"}})
	if err != nil || res.Code != 0 {
		return false, "the current buildx builder cannot be read"
	}
	driver := ""
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		if v, ok := strings.CutPrefix(line, "Driver:"); ok {
			driver = strings.TrimSpace(v)
			break
		}
	}
	switch driver {
	case "":
		return false, "the current buildx builder names no driver"
	case "docker":
	default:
		return true, ""
	}
	res, err = d.Run(ctx, Command{Args: []string{"info", "--format", "{{json .DriverStatus}}"}})
	if err == nil && res.Code == 0 && strings.Contains(string(res.Stdout), containerdSnapshotter) {
		return true, ""
	}
	return false, "the docker build driver exports a build cache only when the daemon uses the containerd image store"
}
