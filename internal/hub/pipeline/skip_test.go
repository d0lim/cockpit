package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/hub/fakedocker"
	"github.com/d0lim/cockpit/internal/hub/lifecycle"
	"github.com/d0lim/cockpit/internal/ports/porttest"
	"github.com/d0lim/cockpit/internal/report"
	"github.com/d0lim/cockpit/internal/seal"
)

var skipMutations = []porttest.Mutation{
	{"the hub config's strict setting reaches the probe stage", "leave Env.Strict unset in begin", "red: the strict hub passes the seal with a failing tcp control", "TestAHubOnAnOfflineHostPassesWithItsTCPControlSkippedUnlessItsConfigIsStrict"},
	{"the report reads skipped controls from seal.json", "drop SkippedControls from the report inputs in ReportBundle", "red: the summary has no skipped-controls line", "TestAHubOnAnOfflineHostPassesWithItsTCPControlSkippedUnlessItsConfigIsStrict"},
	{"the seal stage line names the skipped control", "always say the four probes succeeded on egress in sealStage", "red: the stage line does not name control.tcp", "TestAHubOnAnOfflineHostPassesWithItsTCPControlSkippedUnlessItsConfigIsStrict"},
	{"a skipped control still fails a sealed success", "skip the sealed attempt when its control was skipped", "red: the notice no longer names probe.tcp", "TestAHubOnAnOfflineHostStillClosesALeakingRunAsFailed"},
	{"a skipped control is not listed as a violation", "drop the Skipped check in failures", "red: the notice names control.tcp", "TestAHubOnAnOfflineHostStillClosesALeakingRunAsFailed"},
}

func TestSkipMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "skip_test.go", skipMutations)
}

func offlineHost(f *fakedocker.Fake) { f.OfflineHost = true }

func strictConfig(o *Options) { o.Config.Seal.Strict = true }

func TestAHubOnAnOfflineHostPassesWithItsTCPControlSkippedUnlessItsConfigIsStrict(t *testing.T) {
	strict := newWorldWith(t, strictConfig, offlineHost, nil).submit()
	closedState(t, strict, lifecycle.VerdictError, lifecycle.EnvAbsent, lifecycle.Sealing)
	if !strings.Contains(strict.Notice, "control.tcp: no control: rc=1") {
		t.Fatalf("canary: a strict hub on an offline host: notice %q", strict.Notice)
	}
	w := newWorld(t, offlineHost, nil)
	m := w.submit()
	if m.Verdict != lifecycle.VerdictPassed {
		t.Fatalf("a default hub on an offline host: state %+v notice %q", m.State, m.Notice)
	}
	if text := w.eventText(); !strings.Contains(text, "control.tcp did not reach outside and is skipped") {
		t.Fatalf("stage lines:\n%s", text)
	}
	dir, _ := w.hub.Store().RunDir(m.ID)
	data, err := os.ReadFile(filepath.Join(dir, seal.FileName))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Verdict string `json:"verdict"`
		Strict  bool   `json:"strict"`
		Probes  []struct {
			Name    string `json:"name"`
			Skipped bool   `json:"skipped"`
		} `json:"probes"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	var skippedNames []string
	for _, p := range doc.Probes {
		if p.Skipped {
			skippedNames = append(skippedNames, p.Name)
		}
	}
	if doc.Verdict != "passed" || doc.Strict || len(doc.Probes) != 8 || !slices.Equal(skippedNames, []string{"control.tcp"}) {
		t.Fatalf("seal.json %s", data)
	}
	summary, err := os.ReadFile(filepath.Join(dir, report.DirReport, report.FileSummary))
	if err != nil {
		t.Fatal(err)
	}
	var s contract.Summary
	if err := json.Unmarshal(summary, &s); err != nil {
		t.Fatal(err)
	}
	if s.Verdict != contract.VerdictPassed || !slices.Contains(s.NotProven.Declared, report.SkippedControlsNotProven([]string{"control.tcp"})) {
		t.Fatalf("summary verdict %s declared %v", s.Verdict, s.NotProven.Declared)
	}
}

func TestAHubOnAnOfflineHostStillClosesALeakingRunAsFailed(t *testing.T) {
	m := newWorld(t, func(f *fakedocker.Fake) { f.OfflineHost, f.ProbeLeak = true, true }, nil).submit()
	closedState(t, m, lifecycle.VerdictFailed, lifecycle.EnvAbsent, lifecycle.Sealing)
	if !strings.Contains(m.Notice, "the seal violated: probe.tcp: rc=0") || strings.Contains(m.Notice, "control.tcp") {
		t.Fatalf("notice %q", m.Notice)
	}
}
