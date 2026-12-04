package headless

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/hub/cli"
	"github.com/d0lim/cockpit/internal/hub/config"
	"github.com/d0lim/cockpit/internal/hub/fakedocker"
	"github.com/d0lim/cockpit/internal/ports/porttest"
	"github.com/d0lim/cockpit/internal/report"
)

var skipMutations = []porttest.Mutation{
	{"cockpit run reads the strict setting from the hub config", "leave env.Strict unset in the port block step", "red: the strict run passes with a failing tcp control", "TestAHeadlessRunOnAnOfflineHostSkipsItsTCPControlUnlessTheHubConfigIsStrict"},
	{"the unseal check on an offline host bites on the attempts it can measure", "require all four probes red in Bites whatever was skipped", "red: the offline unseal check fails", "TestTheUnsealCheckOnAnOfflineHostPassesWhenEveryMeasurableProbeTurnsRed"},
}

func TestSkipMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "skip_test.go", skipMutations)
}

func strictHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, config.FileName), []byte("seal:\n  strict: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

func offlineFake() *fakedocker.Fake {
	return newFake(func(f *fakedocker.Fake) { f.OfflineHost = true })
}

func TestAHeadlessRunOnAnOfflineHostSkipsItsTCPControlUnlessTheHubConfigIsStrict(t *testing.T) {
	code, text := runFakeAt(context.Background(), t, toyProject(t), offlineFake(), Options{}, testLimits(), strictHome(t))
	if code != cli.ExitError || !strings.Contains(text, "control.tcp: no control: rc=1") {
		t.Fatalf("canary: an offline host with seal.strict: exit %d\n%s", code, text)
	}
	out := filepath.Join(t.TempDir(), "offline")
	code, text = runFake(t, toyProject(t), offlineFake(), Options{Out: out})
	if code != cli.ExitOK || !strings.Contains(text, "probe 4/4 blocked, control 3/4 reached") || !strings.Contains(text, "control.tcp did not reach outside and is skipped") {
		t.Fatalf("an offline host by default: exit %d\n%s", code, text)
	}
	summary := readJSON(t, filepath.Join(out, "summary.json"))
	declared, _ := summary["notProven"].(map[string]any)["declared"].([]any)
	if summary["verdict"] != "passed" || !slices.Contains(declared, any(report.SkippedControlsNotProven([]string{"control.tcp"}))) {
		t.Fatalf("summary verdict %v declared %v", summary["verdict"], declared)
	}
}

func TestTheUnsealCheckOnAnOfflineHostPassesWhenEveryMeasurableProbeTurnsRed(t *testing.T) {
	code, text := runFake(t, toyProject(t), newFake(nil), Options{UnsealCheck: true})
	if code != cli.ExitOK || !strings.Contains(text, "probe 4/4 reached") || !strings.Contains(text, "the probes turn red") {
		t.Fatalf("canary: an online unseal check: exit %d\n%s", code, text)
	}
	code, text = runFake(t, toyProject(t), offlineFake(), Options{UnsealCheck: true})
	if code != cli.ExitOK || !strings.Contains(text, "probe 3/4 reached") || !strings.Contains(text, "the probes turn red") {
		t.Fatalf("an offline unseal check: exit %d\n%s", code, text)
	}
}
