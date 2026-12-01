package headless

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/d0lim/cockpit/internal/buildcache"
	"github.com/d0lim/cockpit/internal/compose"
	"github.com/d0lim/cockpit/internal/hub/cli"
	"github.com/d0lim/cockpit/internal/runnerbin"
)

func TestIntegrationAHeadlessToyRunWithABuildCacheLeavesTheGatedCacheOfAppAndNoNextDirectory(t *testing.T) {
	if os.Getenv("COCKPIT_INTEGRATION") != "1" {
		t.Skip("needs COCKPIT_INTEGRATION=1, a Docker daemon and scripts/build-runners.sh")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	home := t.TempDir()
	pins := runnerbin.FilePins{Path: filepath.Join(home, "runner-images.json")}
	ensure := func(ctx context.Context) (runnerbin.Image, error) {
		return runnerbin.Ensure(ctx, runnerbin.CLI{}, runnerbin.Lookup, pins)
	}
	if _, err := ensure(ctx); errors.Is(err, runnerbin.ErrNotEmbedded) {
		t.Skip("the runner is not embedded; run scripts/build-runners.sh first")
	}
	cache, err := buildcache.Parse(filepath.Join(t.TempDir(), "layers"))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code := Run(ctx, Options{Project: toyProject(t), BuildCache: cache}, Deps{Docker: compose.CLI{}, EnsureImage: ensure, Home: home, Out: &out, TempDir: t.TempDir()})
	text := out.String()
	if code != cli.ExitOK || !strings.Contains(text, "build cache gate passed: 1 service checked") {
		t.Fatalf("exit %d\n%s", code, text)
	}
	if _, err := os.Stat(filepath.Join(cache.Path(), "app", "index.json")); err != nil {
		t.Fatalf("the cache of app has no index.json: %v\n%s", err, text)
	}
	if left, _ := filepath.Glob(filepath.Join(cache.Path(), "*.next")); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}
