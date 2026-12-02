package calls

import (
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/contract"
)

func TestAnExecCallIsListedOutsideAnyStepAndCarriesItsExecAndStep(t *testing.T) {
	rec := derive(scenario()...)
	exact, traced := bySpans(t, rec, "call:alpha/a1/1", "w3c:x1"), bySpans(t, rec, "w3c:x1", "w3c:x2")
	want := ExecStep{Name: "again", Flow: "alpha", Step: "a1"}
	if exact.Trace != run+"/exec/again" || exact.Link != LinkExact || exact.Exec != want || exact.Step != NoStep {
		t.Fatalf("exec runner call %+v", exact)
	}
	if traced.Link != LinkTraced || traced.Parent != exact.Seq || traced.Exec != want || traced.Step != NoStep {
		t.Fatalf("exec traced call %+v", traced)
	}
	if len(rec.Steps) != 2 || len(rec.Outside) != 3 {
		t.Fatalf("the steps are the suite's: %d steps, %d outside", len(rec.Steps), len(rec.Outside))
	}
	suite := bySpans(t, rec, "call:alpha/a1/1", "w3c:s1")
	if suite.Exec != (ExecStep{}) || suite.Step != 0 {
		t.Fatalf("canary: the suite's own runner call is listed under its step: %+v", suite)
	}
}

func TestBeforeTheReportEveryCallIsOutsideUntiedAndRuleFiveNamesTheRunner(t *testing.T) {
	var early []contract.Signal
	for _, s := range scenario() {
		if s.Collector == "otlp" {
			early = append(early, s)
		}
	}
	rec := derive(early...)
	if rec.Tied || len(rec.Steps) != 0 || len(rec.Outside) != len(rec.Calls) || len(rec.Calls) != 8 {
		t.Fatalf("record %+v", rec)
	}
	for _, c := range rec.Calls {
		if c.Tied || c.Link == LinkExact {
			t.Errorf("call %+v", c)
		}
	}
	if c := bySpans(t, rec, "", "w3c:s1"); c.Rule != RuleRunnerUnheld || c.Caller != RunnerCaller || c.Link != LinkNone {
		t.Fatalf("rule five %+v", c)
	}
	if c := bySpans(t, rec, "w3c:c1", "w3c:l1"); c.Link != LinkTraced || c.Parent != bySpans(t, rec, "", "w3c:s1").Seq {
		t.Fatalf("the call below it is traced to it: %+v", c)
	}
	after := derive(scenario()...)
	if !after.Tied || bySpans(t, after, "call:alpha/a1/1", "w3c:s1").Link != LinkExact {
		t.Fatalf("canary: the report's runner spans tie the calls")
	}
}

func TestKindlessSpansMakeCallsByRulesOneAndTwoOnly(t *testing.T) {
	var kindless []contract.Signal
	for _, s := range scenario() {
		if s.Span != nil && s.Collector == "otlp" {
			body := *s.Span
			body.Kind = ""
			s.Span = &body
		}
		kindless = append(kindless, s)
	}
	rec := derive(kindless...)
	rules := map[Rule]int{}
	for _, c := range rec.Calls {
		rules[c.Rule]++
	}
	want := map[Rule]int{RuleRunnerCall: 2, RuleRunnerLeaf: 1, RuleOtherService: 3}
	if !mapsEqual(rules, want) || rec.Kindless != rec.Spans || rec.Spans != 11 {
		t.Fatalf("rules %v, want %v; %d of %d spans kindless", rules, want, rec.Kindless, rec.Spans)
	}
}

func mapsEqual(a, b map[Rule]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestSpansOfOtherCollectorsTakeNoPart(t *testing.T) {
	foreign := sp{id: "w3c:l1", parent: "w3c:o1", service: "ledger", start: 11, end: 19}.signal()
	foreign.Collector = "pipeline"
	rec := derive(sp{id: "w3c:o1", service: "orders", start: 10, end: 20}.signal(), foreign)
	canary := derive(sp{id: "w3c:o1", service: "orders", start: 10, end: 20}.signal(), sp{id: "w3c:l1", parent: "w3c:o1", service: "ledger", start: 11, end: 19}.signal())
	if len(rec.Calls) != 0 || rec.Spans != 1 || len(canary.Calls) != 1 {
		t.Fatalf("calls %+v, canary %+v", rec.Calls, canary.Calls)
	}
}

func TestWhySaysEachLinkWithItsEvidence(t *testing.T) {
	rec := derive(scenario()...)
	early := derive(append(windowsAB(), sp{id: "w3c:s9", parent: "w3c:" + carriedX, service: "orders", kind: server, start: 50, end: 60}.signal(),
		sp{trace: "w3c:t4", id: "w3c:o9", parent: "w3c:gone", service: "orders", start: 60, end: 70}.signal(),
		sp{trace: "w3c:t4", id: "w3c:l9", parent: "w3c:o9", service: "ledger", start: 61, end: 69}.signal(),
		sp{trace: "w3c:t5", id: "w3c:o8", parent: "w3c:gone", service: "orders", start: 250, end: 260}.signal(),
		sp{trace: "w3c:t5", id: "w3c:l8", parent: "w3c:o8", service: "ledger", start: 251, end: 259}.signal())...)
	cases := []struct {
		rec  Record
		call Call
		want []string
	}{
		{rec, bySpans(t, rec, "call:alpha/a1/1", "w3c:s1"), []string{"The runner sent this request for step alpha › a1", "carried span " + carriedA}},
		{rec, bySpans(t, rec, "call:alpha/a1/1", "w3c:x1"), []string{"step alpha › a1 of exec again"}},
		{rec, bySpans(t, rec, "w3c:c1", "w3c:l1"), []string{"leads to call 1 (cockpit-runner to orders)", "listed under step alpha › a1"}},
		{rec, bySpans(t, rec, "w3c:r1", "w3c:l2"), []string{"root that no call started: task sweep", "while step alpha › a2 ran"}},
		{early, bySpans(t, early, "w3c:o8", "w3c:l8"), []string{"This call started outside every step."}},
		{early, bySpans(t, early, "", "w3c:s9"), []string{"holds no record of started this span while step alpha › a1 ran"}},
		{early, bySpans(t, early, "w3c:o9", "w3c:l9"), []string{"started while step alpha › a1 ran", "breaks at a span the stream does not hold"}},
	}
	links := map[LinkKind]bool{}
	for i, tc := range cases {
		why := tc.rec.Why(int(tc.call.Seq - 1))
		for _, part := range tc.want {
			if !strings.Contains(why, part) {
				t.Errorf("case %d: %q lacks %q", i, why, part)
			}
		}
		links[tc.call.Link] = true
	}
	if len(cases) != 7 || len(links) != 5 {
		t.Fatalf("%d cases cover %d links", len(cases), len(links))
	}
}
