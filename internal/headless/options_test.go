package headless

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRunArgumentsAcceptProjectSuiteOutputsCacheAndFlagsAndRejectEverythingElse(t *testing.T) {
	o, err := Parse([]string{"--project", "toy", "--suite", "smoke", "--unseal-check", "--wire", "--keep", "--build-cache", "layers/", "--out", "bundle", "--archive", "run.tar.gz"})
	if err != nil {
		t.Fatal(err)
	}
	abs := func(p, suffix string) bool { return filepath.IsAbs(p) && strings.HasSuffix(p, suffix) }
	if !abs(o.Project, "/toy") || !abs(o.Out, "/bundle") || !abs(o.Archive, "/run.tar.gz") || !abs(o.BuildCache.Path(), "/layers") || o.Suite != "smoke" || !o.UnsealCheck || !o.Wire || !o.Keep {
		t.Fatalf("options %+v", o)
	}
	bad := map[string][]string{
		"no project":       {"--keep"},
		"project no value": {"--project"},
		"out no value":     {"--project", "x", "--out"},
		"archive empty":    {"--project", "x", "--archive", ""},
		"same path":        {"--project", "x", "--out", "a", "--archive", "a"},
		"unknown flag":     {"--project", "x", "--force"},
		"bad suite":        {"--project", "x", "--suite", "../etc"},
		"uppercase suite":  {"--project", "x", "--suite", "Smoke"},
		"cache no value":   {"--project", "x", "--build-cache"},
		"cache comma":      {"--project", "x", "--build-cache", "/tmp/a,dest=/etc"},
		"cache is the out": {"--project", "x", "--out", "a", "--build-cache", "a"},
	}
	rejected := 0
	for name, args := range bad {
		if _, err := Parse(args); err == nil {
			t.Errorf("%s: %v passed", name, args)
		} else {
			rejected++
		}
	}
	if rejected != 11 {
		t.Fatalf("%d of 11 bad argument lists were rejected", rejected)
	}
}
