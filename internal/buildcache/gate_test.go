package buildcache

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/mask"
	"github.com/d0lim/cockpit/internal/ports/porttest"
)

var gateMutations = []porttest.Mutation{
	{"a clean new cache replaces the old one", "skip swap in gate", "red: app lacks the new blob after the run", "TestACleanNewCacheReplacesTheOldOneAndCountsOnlyItsNewFiles"},
	{"gzip blobs are scanned decompressed", "scan every file as it is in gatekeeper.scan", "red: the planted values inside both compressed gzip blobs pass", "TestAPlantedValueInANewGzipBlobOrJSONFileDropsTheNewCacheAndKeepsTheOld"},
	{"a file outside blobs/sha256 is new even when the old cache has one at its path", "return true from gatekeeper.reused whenever the old cache holds a regular file at the path", "red: the index.json that holds the planted value passes", "TestAPlantedValueInANewGzipBlobOrJSONFileDropsTheNewCacheAndKeepsTheOld"},
	{"a hit keeps the old cache", "swap the services even when a file dropped the cache", "red: app holds the planted blob after the run", "TestAPlantedValueInANewGzipBlobOrJSONFileDropsTheNewCacheAndKeepsTheOld"},
	{"only new files are scanned", "return false at the top of gatekeeper.reused", "red: the old blob that holds the value drops the cache", "TestAnOldBlobIsNotScannedButANewFileAtItsPathWhoseBytesMissItsNameIs"},
	{"a blob is old only when its bytes hash to its name", "skip the digest comparison in gatekeeper.reused", "red: the file at the old blob's path whose bytes miss its name passes with the value", "TestAnOldBlobIsNotScannedButANewFileAtItsPathWhoseBytesMissItsNameIs"},
	{"a zstd blob fails closed", "return no reason for the zstd magic in gatekeeper.scan", "red: the zstd blob passes", "TestAZstdBlobALinkAndABrokenGzipStreamCountAsAHit"},
	{"a file that is not regular fails closed", "skip files that are not regular in gatekeeper.check", "red: the link passes", "TestAZstdBlobALinkAndABrokenGzipStreamCountAsAHit"},
	{"stale next directories are removed before the build", "skip the first removeNext in Dir.Run", "red: the stale app.next is gated and drops the cache", "TestAStaleNextFromAnInterruptedRunAndAFailedBuildLeaveNoNextBehind"},
	{"a failed build leaves no next directory", "return the build error before the last removeNext in Dir.Run", "red: app.next with the planted blob stays after the failed build", "TestAStaleNextFromAnInterruptedRunAndAFailedBuildLeaveNoNextBehind"},
}

func TestGateMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "gate_test.go", gateMutations)
}

const planted = "PLANTED-run-credential-0123456789"

type tree map[string][]byte

func gz(t *testing.T, data string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write([]byte(data)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func blob(data []byte) string {
	sum := sha256.Sum256(data)
	return "blobs/sha256/" + hex.EncodeToString(sum[:])
}

func write(t *testing.T, dir string, files tree) {
	t.Helper()
	for rel, data := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func newCache(t *testing.T, old tree) Dir {
	t.Helper()
	d, err := Parse(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, d.Path(), old)
	return d
}

func exports(t *testing.T, d Dir, files tree) func(context.Context) error {
	return func(context.Context) error {
		write(t, d.Path(), files)
		return nil
	}
}

func finder(t *testing.T) mask.Finder {
	t.Helper()
	m, err := mask.New(mask.Options{Mode: mask.Hub, Known: []string{planted}})
	if err != nil {
		t.Fatal(err)
	}
	return m.Finder()
}

func read(t *testing.T, d Dir, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(d.Path(), rel))
	if err != nil {
		return ""
	}
	return string(data)
}

func nexts(t *testing.T, d Dir) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(d.Path(), "*"+nextSuffix))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

var (
	oldLayer = []byte("old layer")
	oldApp   = tree{"app/" + blob(oldLayer): oldLayer, "app/index.json": []byte(`{"old":true}`)}
)

func TestACleanNewCacheReplacesTheOldOneAndCountsOnlyItsNewFiles(t *testing.T) {
	d := newCache(t, oldApp)
	res, err := d.Run(context.Background(), exports(t, d, tree{
		"app.next/" + blob(oldLayer): oldLayer,
		"app.next/blobs/sha256/new1": gz(t, "new layer"),
		"app.next/index.json":        []byte(`{"new":true}`),
		"app.next/oci-layout":        []byte(`{"imageLayoutVersion":"1.0.0"}`),
		"worker.next/index.json":     []byte(`{"worker":true}`),
	}), finder(t))
	if err != nil || res.Dropped != nil || res.Services != 2 || res.Scanned != 4 {
		t.Fatalf("result %+v %v, want 2 services and 4 new files", res, err)
	}
	if read(t, d, "app/blobs/sha256/new1") == "" || read(t, d, "app/index.json") != `{"new":true}` || read(t, d, "worker/index.json") == "" {
		t.Fatalf("the new cache did not replace the old one")
	}
	if left := nexts(t, d); len(left) != 0 || !strings.Contains(res.String(), "2 services checked, 4 new files scanned") {
		t.Fatalf("left %v, line %q", left, res.String())
	}
}

func TestAPlantedValueInANewGzipBlobOrJSONFileDropsTheNewCacheAndKeepsTheOld(t *testing.T) {
	cases := map[string]tree{
		"gzip blob":                  {"app.next/blobs/sha256/new1": gz(t, strings.Repeat("usr/lib/layer ", 512)+"usr/app/.env\x00TOKEN="+planted+"\n"), "app.next/index.json": []byte(`{}`)},
		"json file":                  {"app.next/blobs/sha256/new1": gz(t, "clean"), "app.next/index.json": []byte(`{"annotations":{"arg":"` + planted + `"}}`)},
		"across the window boundary": {"app.next/blobs/sha256/new1": gz(t, strings.Repeat("x", 1<<20-9)+planted), "app.next/index.json": []byte(`{}`)},
	}
	dropped := 0
	for name, files := range cases {
		if blob := files["app.next/blobs/sha256/new1"]; bytes.Contains(blob, []byte(planted)) {
			t.Fatalf("%s: the gzip blob holds the value uncompressed, so it cannot prove decompression", name)
		}
		d := newCache(t, oldApp)
		res, err := d.Run(context.Background(), exports(t, d, files), finder(t))
		line := res.String()
		switch {
		case err != nil || res.Dropped == nil || res.Dropped.Service != "app":
			t.Errorf("%s: result %+v %v", name, res, err)
		case !strings.HasPrefix(res.Dropped.File, "app.next/") || !strings.Contains(line, res.Dropped.File) || strings.Contains(line, planted):
			t.Errorf("%s: the line %q does not name the file or names the value", name, line)
		case read(t, d, "app/index.json") != `{"old":true}` || read(t, d, "app/blobs/sha256/new1") != "" || len(nexts(t, d)) != 0:
			t.Errorf("%s: the old cache did not stay, or a next directory is left", name)
		default:
			dropped++
		}
	}
	if dropped != 3 {
		t.Fatalf("%d of 3 planted caches were dropped", dropped)
	}
}

func TestAnOldBlobIsNotScannedButANewFileAtItsPathWhoseBytesMissItsNameIs(t *testing.T) {
	layer := gz(t, planted)
	old := tree{"app/" + blob(layer): layer, "app/index.json": []byte(`{}`)}
	d := newCache(t, old)
	res, err := d.Run(context.Background(), exports(t, d, tree{"app.next/" + blob(layer): layer, "app.next/index.json": []byte(`{"new":true}`)}), finder(t))
	if err != nil || res.Dropped != nil || res.Scanned != 1 || read(t, d, "app/index.json") != `{"new":true}` {
		t.Fatalf("result %+v %v, want the cache swapped in with index.json alone scanned", res, err)
	}
	d = newCache(t, old)
	res, err = d.Run(context.Background(), exports(t, d, tree{"app.next/" + blob(layer): []byte("TOKEN=" + planted), "app.next/index.json": []byte(`{}`)}), finder(t))
	if err != nil || res.Dropped == nil || res.Dropped.File != "app.next/"+blob(layer) || res.Scanned != 1 {
		t.Fatalf("result %+v %v, want the file whose bytes miss its name scanned and dropped", res, err)
	}
}

func cut(t *testing.T) []byte {
	t.Helper()
	whole := gz(t, strings.Repeat("usr/lib/layer-file ", 4096))
	if _, err := gzip.NewReader(bytes.NewReader(whole[:len(whole)/2])); err != nil {
		t.Fatalf("canary: the cut stream has no readable gzip header: %v", err)
	}
	return whole[:len(whole)/2]
}

func TestAZstdBlobALinkAndABrokenGzipStreamCountAsAHit(t *testing.T) {
	d := newCache(t, oldApp)
	clean := exports(t, d, tree{"app.next/blobs/sha256/new1": gz(t, "clean"), "app.next/index.json": []byte(`{}`)})
	if res, err := d.Run(context.Background(), clean, finder(t)); err != nil || res.Dropped != nil {
		t.Fatalf("canary: a clean cache is dropped: %+v %v", res, err)
	}
	link := func(context.Context) error {
		write(t, d.Path(), tree{"app.next/index.json": []byte(`{}`)})
		return os.Symlink("/etc/hosts", filepath.Join(d.Path(), "app.next", "blobs"))
	}
	cases := map[string]func(context.Context) error{
		"zstd":        exports(t, d, tree{"app.next/blobs/sha256/z": append([]byte{0x28, 0xb5, 0x2f, 0xfd}, "frame"...)}),
		"broken gzip": exports(t, d, tree{"app.next/blobs/sha256/g": append([]byte{0x1f, 0x8b}, "not a gzip stream"...)}),
		"cut gzip":    exports(t, d, tree{"app.next/blobs/sha256/c": cut(t)}),
		"link":        link,
	}
	hits := 0
	for name, build := range cases {
		res, err := d.Run(context.Background(), build, finder(t))
		if err != nil || res.Dropped == nil || len(nexts(t, d)) != 0 {
			t.Errorf("%s: result %+v %v", name, res, err)
		} else {
			hits++
		}
	}
	if hits != 4 {
		t.Fatalf("%d of 4 unscannable files dropped the cache", hits)
	}
}

func TestAStaleNextFromAnInterruptedRunAndAFailedBuildLeaveNoNextBehind(t *testing.T) {
	stale := tree{"app.next/blobs/sha256/stale": gz(t, planted), "ghost.next/index.json": []byte(`{}`)}
	d := newCache(t, oldApp)
	write(t, d.Path(), stale)
	res, err := d.Run(context.Background(), exports(t, d, tree{"worker.next/index.json": []byte(`{}`)}), finder(t))
	if err != nil || res.Dropped != nil || res.Services != 1 || read(t, d, "worker/index.json") != `{}` {
		t.Fatalf("result %+v %v, want worker alone swapped in", res, err)
	}
	if left := nexts(t, d); len(left) != 0 || read(t, d, "app/index.json") != `{"old":true}` {
		t.Fatalf("left %v, or the old app cache changed", left)
	}
	failed := errors.New("compose build failed")
	_, err = d.Run(context.Background(), func(context.Context) error {
		write(t, d.Path(), tree{"app.next/blobs/sha256/half": gz(t, planted), "app.next/index.json": []byte(`{}`)})
		return failed
	}, finder(t))
	if !errors.Is(err, failed) {
		t.Fatalf("canary: the build error is %v", err)
	}
	if left := nexts(t, d); len(left) != 0 || read(t, d, "app/index.json") != `{"old":true}` {
		t.Fatalf("the failed build left %v, or the old app cache changed", left)
	}
}
