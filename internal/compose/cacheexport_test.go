package compose

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type builderDocker struct {
	inspect Result
	failed  bool
	info    string
}

func (b builderDocker) Run(_ context.Context, cmd Command) (Result, error) {
	switch strings.Join(cmd.Args, " ") {
	case "buildx inspect":
		if b.failed {
			return Result{}, errors.New("buildx is missing")
		}
		return b.inspect, nil
	case "info --format {{json .DriverStatus}}":
		return Result{Stdout: []byte(b.info + "\n")}, nil
	}
	return Result{Code: 1}, nil
}

func inspectOut(driver string) Result {
	return Result{Stdout: []byte("Name:          ci\nDriver:        " + driver + "\nLast Activity: now\n\nNodes:\nName:             ci0\n")}
}

func TestTheCacheExportCheckPassesAContainerdStoreOrABuilderOfItsOwnAndSkipsAnythingElseWithAReason(t *testing.T) {
	const containerd = `[["driver-type","io.containerd.snapshotter.v1"]]`
	const classic = `[["Backing Filesystem","extfs"],["Supports d_type","true"]]`
	cases := []struct {
		name   string
		docker builderDocker
		ok     bool
		reason string
	}{
		{"docker driver on the containerd store", builderDocker{inspect: inspectOut("docker"), info: containerd}, true, ""},
		{"docker-container builder on the classic store", builderDocker{inspect: inspectOut("docker-container"), info: classic}, true, ""},
		{"docker driver on the classic store", builderDocker{inspect: inspectOut("docker"), info: classic}, false, "containerd image store"},
		{"buildx that cannot run", builderDocker{failed: true, info: containerd}, false, "cannot be read"},
		{"buildx that exits non-zero", builderDocker{inspect: Result{Code: 1}, info: containerd}, false, "cannot be read"},
		{"a builder with no driver line", builderDocker{inspect: Result{Stdout: []byte("Name: ci\n")}, info: containerd}, false, "names no driver"},
	}
	checked := 0
	for _, c := range cases {
		ok, reason := CacheExport(context.Background(), c.docker)
		switch {
		case ok != c.ok:
			t.Errorf("%s: ok %v, want %v (%q)", c.name, ok, c.ok, reason)
		case c.ok && reason != "":
			t.Errorf("%s: a passing check gives the reason %q", c.name, reason)
		case !c.ok && !strings.Contains(reason, c.reason):
			t.Errorf("%s: reason %q, want it to mention %q", c.name, reason, c.reason)
		default:
			checked++
		}
	}
	if checked != len(cases) || checked != 6 {
		t.Fatalf("%d of %d cases held", checked, len(cases))
	}
}
