package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/ports/porttest"
)

var callsMaskMutations = []porttest.Mutation{
	{"a target name passes the run masker on each read", "return t.Name unmasked from callsTargets", "red: the learned value is in targets", "TestEveryStringOfTheCallsViewIsMaskedOnEachReadEvenAfterTheCacheReadIt"},
	{"a step's id and title pass the run masker", "return s.Step and the title unmasked from callsStep", "red: the learned value is in steps", "TestEveryStringOfTheCallsViewIsMaskedOnEachReadEvenAfterTheCacheReadIt"},
	{"a head's path, root and step pass the run masker", "return c.Path, c.Root and the step unmasked from tracedHead", "red: the learned value is in the heads", "TestEveryStringOfTheCallsViewIsMaskedOnEachReadEvenAfterTheCacheReadIt"},
	{"the selection names a step by its masked id", "build the row steps of Calls from the unmasked step ids", "red: the step echo holds the value and the masked id selects nothing", "TestEveryStringOfTheCallsViewIsMaskedOnEachReadEvenAfterTheCacheReadIt"},
	{"the target filter compares masked names", "compare the unmasked target of each row in Calls", "red: the masked target selects no call", "TestEveryStringOfTheCallsViewIsMaskedOnEachReadEvenAfterTheCacheReadIt"},
	{"the reason passes the run masker", "return rec.Why(i) unmasked from TracedCall", "red: the learned value is in why", "TestTheTracedCallViewMasksItsHeadStepAndReasonWithAValueLearnedLater"},
	{"the traced call's step passes the run masker", "return rec.Steps[s].Step unmasked from TracedCall", "red: the learned value is in the step", "TestTheTracedCallViewMasksItsHeadStepAndReasonWithAValueLearnedLater"},
}

func TestCallsMaskMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "callsmask_test.go", callsMaskMutations)
}

func masked(text string) bool {
	return !strings.Contains(text, planted) && strings.Contains(text, "****")
}

func learnedWorld(t *testing.T) *callsWorld {
	t.Helper()
	w := newCallsWorld(t)
	w.seedRun(t, planted)
	if _, raw := w.f.get(w.base + "?scope=flow&flow=alpha"); !strings.Contains(string(raw), planted) {
		t.Fatalf("canary: before the run learns it, the value reaches the view: %s", raw)
	}
	w.learned.Store(true)
	return w
}

func TestEveryStringOfTheCallsViewIsMaskedOnEachReadEvenAfterTheCacheReadIt(t *testing.T) {
	w := learnedWorld(t)
	v := getCalls(t, w.f, w.base)
	if v.Scope != WireScopeStep || !masked(v.Step) || len(v.Calls) != 1 || !masked(v.Calls[0].Target) || !masked(v.Calls[0].Step) {
		t.Fatalf("the default selection %q and its head %+v", v.Step, v.Calls)
	}
	if !masked(v.Steps[1].Step) || !masked(v.Steps[1].Title) || !masked(v.Targets[2].Name) || v.Steps[0].Step != "a1" || v.Targets[0].Name != "orders" {
		t.Fatalf("steps %+v targets %+v", v.Steps, v.Targets)
	}
	flow := getCalls(t, w.f, w.base+"?scope=flow&flow=alpha")
	outside := getCalls(t, w.f, w.base+"?scope=outside")
	if len(flow.Calls) != 3 || !masked(flow.Calls[1].Path) || len(outside.Calls) != 1 || !masked(outside.Calls[0].Root) {
		t.Fatalf("flow %+v outside %+v", flow.Calls, outside.Calls)
	}
	for _, path := range []string{w.base, w.base + "?scope=flow&flow=alpha", w.base + "?scope=outside"} {
		if _, raw := w.f.get(path); !masked(string(raw)) {
			t.Errorf("%s: %s", path, raw)
		}
	}
	byStep := getCalls(t, w.f, w.base+"?flow=alpha&step="+url.QueryEscape(v.Steps[1].Step))
	byTarget := getCalls(t, w.f, w.base+"?scope=flow&flow=alpha&target="+url.QueryEscape(v.Targets[2].Name))
	if byStep.Total != 1 || byStep.Calls[0].Seq != 3 || byTarget.Total != 1 || byTarget.Calls[0].Seq != 3 {
		t.Fatalf("a masked name selects its row: step %+v target %+v", byStep, byTarget)
	}
}

func TestTheTracedCallViewMasksItsHeadStepAndReasonWithAValueLearnedLater(t *testing.T) {
	w := learnedWorld(t)
	for _, seq := range []string{"3", "4"} {
		status, raw := w.f.get(w.base + "/" + seq)
		var v TracedCallView
		json.Unmarshal(raw, &v)
		if status != http.StatusOK || !masked(string(raw)) || !masked(v.Why) {
			t.Fatalf("call %s: %d %s", seq, status, raw)
		}
		if seq == "3" && (!masked(v.Step) || !masked(v.Head.Target) || v.Flow != "alpha") {
			t.Fatalf("call 3 %+v", v)
		}
		if seq == "4" && (!masked(v.Head.Root) || v.Step != "") {
			t.Fatalf("call 4 %+v", v)
		}
	}
}
