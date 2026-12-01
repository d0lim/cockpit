package compose

import (
	"bytes"
	"os"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/d0lim/cockpit/internal/buildcache"
	"github.com/d0lim/cockpit/internal/ports/porttest"
)

var cacheHarnessMutations = []porttest.Mutation{
	{"only services that declare build get cache references", "drop the model.Builds check in Harness", "red: builder, cache, db and seed get a build section", "TestWithABuildCacheOnlyTheServicesThatDeclareBuildGetOverridingCacheReferences"},
	{"the references replace the commit's own cache settings", "drop the !override tags from the references", "red: cache_from and cache_to carry no !override tag", "TestWithABuildCacheOnlyTheServicesThatDeclareBuildGetOverridingCacheReferences"},
	{"a build reset in a later file takes the service out of the build services", "record every build key as a build in Model.add", "red: app with build: !reset gets references", "TestADottedServiceNameAndABuildResetInALaterFileGetNoCacheReferences"},
	{"without a build cache the harness is unchanged", "ignore the ok result of Dir.Refs in Harness", "red: the toy harness differs from the golden file", "TestAHarnessWithoutABuildCacheIsByteForByteTheGoldenFile"},
}

func TestCacheHarnessMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "harness_cache_test.go", cacheHarnessMutations)
}

func testCache(t *testing.T) buildcache.Dir {
	t.Helper()
	d, err := buildcache.Parse("/var/cache/cockpit")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func cachedHarness(t *testing.T, mutate func(dir string)) (map[string]any, yaml.Node) {
	t.Helper()
	loaded, err := loadToy(t, mutate)
	if err != nil {
		t.Fatal(err)
	}
	doc, node, _ := harnessDocFrom(t, HarnessInput{RunID: runID, RunnerImage: "cockpit-runner:0123456789ab", PortBase: 22100, Layout: testLayout(t), Loaded: loaded, BuildCache: testCache(t)})
	return doc, node
}

func mapValue(n *yaml.Node, path ...string) *yaml.Node {
	for _, key := range path {
		if n.Kind == yaml.DocumentNode {
			n = n.Content[0]
		}
		var next *yaml.Node
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				next = n.Content[i+1]
			}
		}
		if next == nil {
			return nil
		}
		n = next
	}
	return n
}

func TestWithABuildCacheOnlyTheServicesThatDeclareBuildGetOverridingCacheReferences(t *testing.T) {
	doc, node := cachedHarness(t, nil)
	for key, want := range map[string]string{"cache_from": "type=local,src=/var/cache/cockpit/app", "cache_to": "type=local,dest=/var/cache/cockpit/app.next,mode=max"} {
		ref := mapValue(&node, "services", "app", "build", key)
		if ref == nil || ref.Tag != "!override" || len(ref.Content) != 1 || ref.Content[0].Value != want {
			t.Errorf("app build.%s is %+v, want !override [%s]", key, ref, want)
		}
	}
	built := 0
	for name, svc := range doc["services"].(map[string]any) {
		if _, ok := svc.(map[string]any)["build"]; ok {
			built++
			if name != "app" {
				t.Errorf("%s gets a build section", name)
			}
		}
	}
	if built != 1 {
		t.Fatalf("%d services get a build section, want app alone", built)
	}
}

func TestADottedServiceNameAndABuildResetInALaterFileGetNoCacheReferences(t *testing.T) {
	doc, _ := cachedHarness(t, func(d string) {
		replaceIn(t, d+"/compose.yaml", "\n  seed:\n    image:", "\n  api.v2:\n    build:\n      context: ./mock\n  worker:\n    build:\n      context: ./mock\n  seed:\n    image:")
		replaceIn(t, d+"/compose.sealed-app.yaml", "    build:\n      context: ${RUN_BUILD:?}/mock\n      dockerfile: Dockerfile.sealed\n", "    build: !reset null\n")
	})
	services := doc["services"].(map[string]any)
	if _, ok := services["worker"].(map[string]any)["build"]; !ok {
		t.Fatalf("canary: worker, which declares build, gets no references: %v", services["worker"])
	}
	for _, name := range []string{"api.v2", "app"} {
		if b, ok := services[name].(map[string]any)["build"]; ok {
			t.Errorf("%s gets %v", name, b)
		}
	}
}

func TestAHarnessWithoutABuildCacheIsByteForByteTheGoldenFile(t *testing.T) {
	want, err := os.ReadFile(harnessGolden)
	if err != nil {
		t.Fatal(err)
	}
	in := goldenInput(t)
	in.BuildCache = testCache(t)
	cached, err := Harness(in)
	if err != nil || bytes.Equal(cached, want) || !bytes.Contains(cached, []byte("app.next")) {
		t.Fatalf("canary: the harness with a build cache has no references: %v", err)
	}
	in.BuildCache = buildcache.Dir{}
	got, err := Harness(in)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("the harness without a build cache differs from %s: %v\n%s", harnessGolden, err, got)
	}
	if bytes.Contains(got, []byte("cache_from")) {
		t.Fatalf("the harness without a build cache has a cache reference")
	}
}
