package seal

import (
	"context"
	"testing"

	"github.com/d0lim/cockpit/internal/ports/porttest"
)

var skipMutations = []porttest.Mutation{
	{"a failing outside control is skipped by default", "keep judgeControl inconclusive on rc != 0 when not strict", "red: the default run with a failing tcp control is an error", "TestAFailingOutsideControlIsSkippedByDefaultAndKeptInconclusiveWhenStrict"},
	{"a strict host keeps a failing control inconclusive", "skip failing outside controls whatever strict says", "red: the strict run with a failing tcp control passes", "TestAFailingOutsideControlIsSkippedByDefaultAndKeptInconclusiveWhenStrict"},
	{"a skipped control counts neither as a violation nor as inconclusive", "treat a skipped result as inconclusive in Verdict", "red: the default run with a skipped control is an error", "TestAFailingOutsideControlIsSkippedByDefaultAndKeptInconclusiveWhenStrict"},
	{"a skipped control still fails the seal on a sealed success or a canary knock", "skip the sealed attempt when its control was skipped", "red: probe.tcp rc=0 with a skipped tcp control passes", "TestASkippedControlStillFailsTheSealOnASealedSuccessOrACanaryKnock"},
	{"the canary control is never skipped", "let judgeControl skip the host attempt when not strict", "red: a failed canary control passes", "TestTheCanaryControlAndAControlThatPrintsNothingAreNeverSkipped"},
	{"a control that prints nothing is never skipped", "skip a control without result lines when not strict", "red: a control that printed nothing passes", "TestTheCanaryControlAndAControlThatPrintsNothingAreNeverSkipped"},
}

func TestSkipMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "skip_test.go", skipMutations)
}

func runProbes(strict bool, sealed, control ProbeRun, sealedKnocks, controlKnocks int) []Result {
	c := &fakeCanary{}
	return Probes(context.Background(), fakeProbes(c, sealed, control, sealedKnocks, controlKnocks), c, 22099, strict)
}

func skipped(results []Result) []string {
	var out []string
	for _, r := range results {
		if r.Skipped {
			out = append(out, r.Name)
		}
	}
	return out
}

func TestAFailingOutsideControlIsSkippedByDefaultAndKeptInconclusiveWhenStrict(t *testing.T) {
	sealed, tcpDown := ProbeRun{Lines: lines(1, 1, 1, 1)}, ProbeRun{Lines: lines(1, 0, 0, 0)}
	strict := runProbes(true, sealed, tcpDown, 0, 1)
	if Verdict(strict) != "error" || !byName(strict, "control.tcp").Inconclusive || len(skipped(strict)) != 0 {
		t.Fatalf("canary: a strict host with a failing tcp control: verdict %s %+v", Verdict(strict), strict)
	}
	auto := runProbes(false, sealed, tcpDown, 0, 1)
	if Verdict(auto) != "passed" {
		t.Fatalf("a failing tcp control by default: verdict %s %+v", Verdict(auto), auto)
	}
	tcp := byName(auto, "control.tcp")
	if !tcp.Skipped || tcp.OK || tcp.Inconclusive || tcp.Detail != "skipped: did not reach outside (rc=1)" {
		t.Fatalf("control.tcp %+v", tcp)
	}
	if got := SkippedControls(auto); len(got) != 1 || got[0] != "control.tcp" {
		t.Fatalf("skipped %v, want only control.tcp", got)
	}
	for _, name := range []string{"probe.tcp", "control.dns", "control.host", "control.udp"} {
		if r := byName(auto, name); !r.OK || r.Skipped {
			t.Errorf("%s %+v", name, r)
		}
	}
	allDown := runProbes(false, sealed, ProbeRun{Lines: lines(1, 1, 0, 1)}, 0, 1)
	if Verdict(allDown) != "passed" || len(SkippedControls(allDown)) != 3 || !byName(allDown, "control.host").OK {
		t.Fatalf("every outside control down: verdict %s skipped %v", Verdict(allDown), SkippedControls(allDown))
	}
	if online := runProbes(false, sealed, ProbeRun{Lines: lines(0, 0, 0, 0)}, 0, 1); len(skipped(online)) != 0 || Verdict(online) != "passed" {
		t.Fatalf("a host that reaches outside skipped %v", skipped(online))
	}
}

func TestASkippedControlStillFailsTheSealOnASealedSuccessOrACanaryKnock(t *testing.T) {
	tcpDown := ProbeRun{Lines: lines(1, 0, 0, 0)}
	leak := runProbes(false, ProbeRun{Lines: lines(0, 1, 1, 1)}, tcpDown, 0, 1)
	if r := byName(leak, "probe.tcp"); r.OK || r.Inconclusive || r.Skipped || Verdict(leak) != "failed" {
		t.Fatalf("a sealed tcp success with a skipped tcp control: %+v verdict %s", r, Verdict(leak))
	}
	knock := runProbes(false, ProbeRun{Lines: lines(1, 1, 1, 1)}, tcpDown, 1, 1)
	if r := byName(knock, "probe.host"); r.OK || r.Inconclusive || r.Skipped || Verdict(knock) != "failed" {
		t.Fatalf("a canary knock during the sealed run: %+v verdict %s", r, Verdict(knock))
	}
	hostRC := runProbes(false, ProbeRun{Lines: lines(1, 1, 0, 1)}, tcpDown, 0, 1)
	if Verdict(hostRC) != "failed" {
		t.Fatalf("a sealed canary rc=0: verdict %s", Verdict(hostRC))
	}
}

func TestTheCanaryControlAndAControlThatPrintsNothingAreNeverSkipped(t *testing.T) {
	sealed := ProbeRun{Lines: lines(1, 1, 1, 1)}
	cases := map[string][]Result{
		"canary control rc=1":          runProbes(false, sealed, ProbeRun{Lines: lines(1, 1, 1, 1)}, 0, 0),
		"canary control never landed":  runProbes(false, sealed, ProbeRun{Lines: lines(1, 0, 0, 0)}, 0, 0),
		"canary control knocked twice": runProbes(false, sealed, ProbeRun{Lines: lines(1, 0, 0, 0)}, 0, 2),
	}
	for name, results := range cases {
		host := byName(results, "control.host")
		if Verdict(results) != "error" || !host.Inconclusive || host.Skipped {
			t.Errorf("%s: verdict %s control.host %+v", name, Verdict(results), host)
		}
	}
	silent := runProbes(false, sealed, ProbeRun{Code: 125}, 0, 0)
	if Verdict(silent) != "error" || len(skipped(silent)) != 0 || !byName(silent, "control.tcp").Inconclusive {
		t.Fatalf("a silent control: verdict %s skipped %v", Verdict(silent), skipped(silent))
	}
}
