package headless

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/buildcache"
	"github.com/d0lim/cockpit/internal/compose"
	"github.com/d0lim/cockpit/internal/hub/cli"
	"github.com/d0lim/cockpit/internal/hub/fakedocker"
	"github.com/d0lim/cockpit/internal/ports/porttest"
)

var buildCacheMutations = []porttest.Mutation{
	{"the two build calls run from the cache directory and no other call does", "pass an empty directory to Project.Build in Env.Build", "red: compose build and the builder run with no working directory", "TestWithABuildCacheTheBuildCallsRunFromItAndTheHarnessPointsAppAtIt"},
	{"the build stage passes the new cache through the gate", "call r.env.Build directly whatever the options say", "red: the clean cache is never swapped in and the build line names no gate", "TestAPlantedValueInTheNewCacheDropsItAndTheRunStillPasses"},
	{"a dropped cache leaves the verdict alone", "return an error from the build step when the gate drops the cache", "red: the planted run exits 2 instead of 0", "TestAPlantedValueInTheNewCacheDropsItAndTheRunStillPasses"},
	{"run.log warns about the dropped cache by service and file", "drop the warning in run.build", "red: run.log lacks the warning", "TestAPlantedValueInTheNewCacheDropsItAndTheRunStillPasses"},
}

func TestBuildCacheMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "buildcache_test.go", buildCacheMutations)
}

func cacheIn(t *testing.T) buildcache.Dir {
	t.Helper()
	d, err := buildcache.Parse(filepath.Join(t.TempDir(), "layers"))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func exportsOnBuild(t *testing.T, f *fakedocker.Fake, d buildcache.Dir, layer string) {
	f.OnVerb = func(verb string) {
		if verb != "compose build" {
			return
		}
		var blob bytes.Buffer
		w := gzip.NewWriter(&blob)
		w.Write([]byte(strings.Repeat("usr/lib/layer ", 256) + layer))
		w.Close()
		for rel, data := range map[string][]byte{"app.next/blobs/sha256/new1": blob.Bytes(), "app.next/index.json": []byte(`{"new":true}`)} {
			p := filepath.Join(d.Path(), rel)
			os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, data, 0o644); err != nil {
				t.Error(err)
			}
		}
	}
}

func TestWithABuildCacheTheBuildCallsRunFromItAndTheHarnessPointsAppAtIt(t *testing.T) {
	d := cacheIn(t)
	f := newFake(nil)
	code, text := runFake(t, toyProject(t), f, Options{Keep: true, BuildCache: d})
	m := keptDir.FindStringSubmatch(text)
	if code != cli.ExitOK || m == nil {
		t.Fatalf("exit %d\n%s", code, text)
	}
	harness, err := os.ReadFile(filepath.Join(m[1], compose.HarnessFile))
	if err != nil || !bytes.Contains(harness, []byte("type=local,src="+d.Path()+"/app")) {
		t.Fatalf("the harness does not point app at the cache: %v\n%s", err, harness)
	}
	fromCache := map[string]int{}
	for _, c := range f.Calls() {
		verb := fakedocker.Verb(c.Args)
		switch {
		case c.Dir == d.Path():
			fromCache[verb]++
		case c.Dir != "":
			t.Errorf("%s runs from %s", verb, c.Dir)
		}
	}
	if fromCache["compose build"] != 1 || fromCache["compose run builder"] != 1 || len(fromCache) != 2 {
		t.Fatalf("calls run from the cache: %v, want compose build and the builder once each", fromCache)
	}
	plain := newFake(nil)
	if code, text := runFake(t, toyProject(t), plain, Options{}); code != cli.ExitOK {
		t.Fatalf("exit %d\n%s", code, text)
	}
	for _, c := range plain.Calls() {
		if c.Dir != "" {
			t.Errorf("without a cache %s runs from %s", fakedocker.Verb(c.Args), c.Dir)
		}
	}
}

func TestAPlantedValueInTheNewCacheDropsItAndTheRunStillPasses(t *testing.T) {
	d := cacheIn(t)
	clean := newFake(nil)
	exportsOnBuild(t, clean, d, "a clean layer")
	code, text := runFake(t, toyProject(t), clean, Options{BuildCache: d})
	if _, err := os.Stat(filepath.Join(d.Path(), "app", "blobs", "sha256", "new1")); code != cli.ExitOK || err != nil || !strings.Contains(text, "build cache gate passed: 1 service checked, 2 new files scanned") {
		t.Fatalf("canary: a clean cache is not swapped in (exit %d, %v)\n%s", code, err, text)
	}
	if err := os.WriteFile(filepath.Join(d.Path(), "app", "index.json"), []byte(`{"old":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	f := newFake(nil)
	exportsOnBuild(t, f, d, "TOKEN="+planted)
	code, text = runFake(t, toyProject(t), f, Options{BuildCache: d, Keep: true})
	m := keptDir.FindStringSubmatch(text)
	if code != cli.ExitOK || m == nil || !strings.Contains(text, "verdict passed") {
		t.Fatalf("the planted run did not pass: exit %d\n%s", code, text)
	}
	if !strings.Contains(text, "build cache dropped, the old one stays: app.next/blobs/sha256/new1 holds a value of the run's credentials") || strings.Contains(text, planted) {
		t.Fatalf("the build line does not name the file, or names the value\n%s", text)
	}
	if old, err := os.ReadFile(filepath.Join(d.Path(), "app", "index.json")); err != nil || string(old) != `{"old":true}` {
		t.Fatalf("the old cache did not stay: %q %v", old, err)
	}
	if left, _ := filepath.Glob(filepath.Join(d.Path(), "*.next")); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
	log, err := os.ReadFile(filepath.Join(m[1], logFile))
	if err != nil || !bytes.Contains(log, []byte("the build cache gate dropped the new cache")) || !bytes.Contains(log, []byte("service=app")) || bytes.Contains(log, []byte(planted)) {
		t.Fatalf("run.log does not warn by service and file, or names the value: %v\n%s", err, log)
	}
}
