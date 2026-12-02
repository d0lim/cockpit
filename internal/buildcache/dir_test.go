package buildcache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/ports/porttest"
)

var dirMutations = []porttest.Mutation{
	{"a path that would change a cache reference is refused", "drop the character checks in Parse", "red: the paths with a comma, an equals sign, a quote, a dollar sign and a newline parse", "TestABuildCachePathBecomesAbsoluteAndCleanAndAPathThatWouldChangeACacheReferenceIsRefused"},
	{"a refused path is not echoed in the error", "print raw with %q in the error of Parse", "red: the error of a refused path names the path", "TestABuildCachePathBecomesAbsoluteAndCleanAndAPathThatWouldChangeACacheReferenceIsRefused"},
	{"only a plain service name gets references", "drop the serviceName check in Dir.Refs", "red: the service .. gets references that lead out of the directory", "TestOnlyAPlainServiceNameGetsReferencesAndOnlyWhenTheCacheIsSet"},
	{"a directory that was not set gives no references", "drop the Set check in Dir.Refs", "red: the zero Dir gives app references", "TestOnlyAPlainServiceNameGetsReferencesAndOnlyWhenTheCacheIsSet"},
}

func TestDirMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "dir_test.go", dirMutations)
}

func TestABuildCachePathBecomesAbsoluteAndCleanAndAPathThatWouldChangeACacheReferenceIsRefused(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse("cache/../layers/")
	if err != nil || d.Path() != filepath.Join(wd, "layers") || !d.Set() {
		t.Fatalf("canary: a relative path parses to %q: %v", d.Path(), err)
	}
	refused := 0
	for _, raw := range []string{"/tmp/a,dest=/etc", "/tmp/a=b", `/tmp/a"b`, "/tmp/$HOME", "/tmp/a\nb", ""} {
		got, err := Parse(raw)
		switch {
		case err == nil:
			t.Errorf("%q parses to %q", raw, got.Path())
		case raw != "" && (strings.Contains(err.Error(), raw) || !strings.Contains(err.Error(), "cannot carry")):
			t.Errorf("the error %q names the path or not the reason", err)
		default:
			refused++
		}
	}
	if refused != 6 {
		t.Fatalf("%d of 6 paths were refused", refused)
	}
}

func TestOnlyAPlainServiceNameGetsReferencesAndOnlyWhenTheCacheIsSet(t *testing.T) {
	d, err := Parse("/var/cache/cockpit")
	if err != nil {
		t.Fatal(err)
	}
	from, to, ok := d.Refs("api_v2-x")
	if !ok || from != "type=local,src=/var/cache/cockpit/api_v2-x" || to != "type=local,dest=/var/cache/cockpit/api_v2-x.next,mode=min" {
		t.Fatalf("canary: api_v2-x gets %q %q %v", from, to, ok)
	}
	none := 0
	for _, name := range []string{"..", ".", "a.b", "app.next", "a/b", ""} {
		if from, to, ok := d.Refs(name); ok {
			t.Errorf("%q gets %q %q", name, from, to)
		} else {
			none++
		}
	}
	if none != 6 {
		t.Fatalf("%d of 6 names got no references", none)
	}
	if from, to, ok := (Dir{}).Refs("app"); ok {
		t.Fatalf("a directory that was not set gives %q %q", from, to)
	}
}
