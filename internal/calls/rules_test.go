package calls

import (
	"testing"

	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/tracectx"
)

const (
	server   = contract.SpanKindServer
	client   = contract.SpanKindClient
	producer = contract.SpanKindProducer
	consumer = contract.SpanKindConsumer
	internal = contract.SpanKindInternal
)

func TestEachTargetRuleMakesItsCallFromItsCallerSide(t *testing.T) {
	cases := []struct {
		rule           Rule
		sigs           []contract.Signal
		caller, target string
		span, served   string
	}{
		{RuleRunnerCall, []contract.Signal{
			step("", "alpha", "a1", 0, 100), runnerCall("", "alpha", "a1", 1, 10, "orders:8080", "00f067aa0ba902b7"),
			sp{id: "w3c:s1", parent: "call:alpha/a1/1", service: "orders", start: 11, end: 14}.signal(),
		}, RunnerCaller, "orders", "call:alpha/a1/1", "w3c:s1"},
		{RuleOtherService, []contract.Signal{
			sp{id: "w3c:o1", service: "orders", start: 10, end: 20}.signal(),
			sp{id: "w3c:l1", parent: "w3c:o1", service: "ledger", start: 11, end: 19}.signal(),
		}, "orders", "ledger", "w3c:o1", "w3c:l1"},
		{RuleOwnClient, []contract.Signal{
			sp{id: "w3c:o1", parent: "w3c:o0", service: "orders", kind: client, start: 10, end: 20}.signal(),
			sp{id: "w3c:o2", parent: "w3c:o1", service: "orders", kind: server, start: 11, end: 19}.signal(),
		}, "orders", "orders", "w3c:o1", "w3c:o2"},
		{RuleLink, []contract.Signal{
			sp{trace: "w3c:t1", id: "w3c:p1", service: "orders", kind: producer, start: 10, end: 11}.signal(),
			sp{trace: "w3c:t2", id: "w3c:q1", service: "ledger", kind: consumer, start: 30, end: 31, links: []contract.SpanLink{{TraceID: "w3c:t1", SpanID: "w3c:p1"}}}.signal(),
		}, "orders", "ledger", "w3c:p1", "w3c:q1"},
		{RuleRunnerUnheld, []contract.Signal{
			sp{id: "w3c:s1", parent: "w3c:0123456789abcdef", service: "orders", kind: server, start: 10, end: 20}.signal(),
		}, RunnerCaller, "orders", "", "w3c:s1"},
		{RuleUnknownCaller, []contract.Signal{
			sp{trace: "w3c:t9", id: "w3c:s1", parent: "w3c:gone", service: "ledger", kind: consumer, start: 10, end: 20}.signal(),
		}, "", "ledger", "", "w3c:s1"},
	}
	covered := map[Rule]bool{}
	for _, tc := range cases {
		c := bySpans(t, derive(tc.sigs...), tc.span, tc.served)
		if c.Rule != tc.rule || c.Caller != tc.caller || c.Target != tc.target || c.Named != NamedServed {
			t.Errorf("rule %d: %+v", tc.rule, c)
		}
		covered[tc.rule] = true
	}
	for _, r := range targetRules {
		if !covered[r.rule] {
			t.Errorf("rule %d of the table has no case", r.rule)
		}
	}
	if len(cases) != 6 || len(targetRules) != 6 || len(covered) != 6 {
		t.Fatalf("%d cases for %d rules", len(cases), len(targetRules))
	}
}

func TestASpanThatNoRuleHoldsForIsNoTargetSide(t *testing.T) {
	rec := derive(
		sp{id: "w3c:o1", service: "orders", start: 10, end: 50}.signal(),
		sp{id: "w3c:o2", parent: "w3c:o1", service: "orders", kind: internal, start: 11, end: 49}.signal(),
		sp{id: "w3c:o3", parent: "w3c:o2", service: "orders", kind: server, start: 12, end: 48}.signal(),
		sp{id: "w3c:o4", parent: "w3c:gone", service: "orders", kind: internal, start: 13, end: 47}.signal(),
		sp{id: "w3c:o5", service: "orders", start: 14, end: 15}.signal(),
	)
	if len(rec.Calls) != 0 || rec.Spans != 5 || rec.Kindless != 2 {
		t.Fatalf("inner work and kindless roots make no call: %+v", rec)
	}
	canary := derive(sp{id: "w3c:o3", service: "orders", kind: server, start: 12, end: 48}.signal())
	if only(t, canary).Rule != RuleUnknownCaller {
		t.Fatalf("canary: a server root is a target side")
	}
}

func TestAConsumerMakesOneCallPerLinkedProducerTheStreamHolds(t *testing.T) {
	rec := derive(
		sp{trace: "w3c:t1", id: "w3c:p1", service: "orders", kind: producer, start: 10, end: 11}.signal(),
		sp{trace: "w3c:t1", id: "w3c:p2", service: "payments", kind: producer, start: 12, end: 13}.signal(),
		sp{trace: "w3c:t1", id: "w3c:i1", service: "payments", kind: internal, start: 12, end: 13}.signal(),
		sp{trace: "w3c:t2", id: "w3c:q1", service: "ledger", kind: consumer, start: 30, end: 31, links: []contract.SpanLink{
			{TraceID: "w3c:t1", SpanID: "w3c:p1"}, {TraceID: "w3c:t1", SpanID: "w3c:p2"}, {TraceID: "w3c:t1", SpanID: "w3c:p1"},
			{TraceID: "w3c:t1", SpanID: "w3c:i1"}, {TraceID: "w3c:t1", SpanID: "w3c:gone"},
		}}.signal(),
	)
	links := 0
	for _, c := range rec.Calls {
		if c.Rule == RuleLink {
			links++
		}
		if c.Rule != RuleLink && c.Rule != RuleClientLeaf {
			t.Errorf("call %+v", c)
		}
	}
	if links != 2 || bySpans(t, rec, "w3c:p2", "w3c:q1").Caller != "payments" {
		t.Fatalf("calls %+v", rec.Calls)
	}
}

func TestALinkThatNamesTheW3CIdOfARunnerStartedTraceFindsItsProducerThere(t *testing.T) {
	exec := run + "/exec/again"
	for trace, w3c := range map[string]string{run: tracectx.TraceID(run), exec: tracectx.ExecTraceID(run, "again")} {
		rec := derive(
			step(exec, "alpha", "a1", 0, 1),
			sp{trace: trace, id: "w3c:p1", parent: "w3c:x", service: "orders", kind: producer, start: 10, end: 11}.signal(),
			sp{trace: "w3c:t2", id: "w3c:q1", service: "ledger", kind: consumer, start: 30, end: 31, links: []contract.SpanLink{{TraceID: "w3c:" + w3c, SpanID: "w3c:p1"}}}.signal(),
		)
		if c := bySpans(t, rec, "w3c:p1", "w3c:q1"); c.Rule != RuleLink || c.Trace != trace {
			t.Errorf("%s: %+v", trace, c)
		}
	}
}

func TestACallerSideWithSeveralTargetSidesMakesOneCallForEach(t *testing.T) {
	rec := derive(
		sp{id: "w3c:o1", service: "orders", start: 10, end: 20}.signal(),
		sp{id: "w3c:l1", parent: "w3c:o1", service: "ledger", start: 11, end: 12}.signal(),
		sp{id: "w3c:m1", parent: "w3c:o1", service: "mail", start: 13, end: 14}.signal(),
	)
	if len(rec.Calls) != 2 || rec.Calls[0].Target != "ledger" || rec.Calls[1].Target != "mail" {
		t.Fatalf("calls %+v", rec.Calls)
	}
}

func TestOnlyTheInnermostSendingSpanWithNothingBelowItMakesACallOfItsOwn(t *testing.T) {
	rec := derive(
		step("", "alpha", "a1", 0, 100), runnerCall("", "alpha", "a1", 1, 10, "mock-psp:9000", ""),
		sp{id: "w3c:s1", service: "orders", kind: server, start: 20, end: 90}.signal(),
		sp{id: "w3c:c1", parent: "w3c:s1", service: "orders", kind: client, start: 21, end: 40, attrs: contract.Attrs{"peer.service": "outer"}}.signal(),
		sp{id: "w3c:c2", parent: "w3c:c1", service: "orders", kind: client, start: 22, end: 39, attrs: contract.Attrs{"peer.service": "mock-psp"}}.signal(),
		sp{id: "w3c:c3", parent: "w3c:s1", service: "orders", kind: client, start: 41, end: 60}.signal(),
		sp{id: "w3c:i3", parent: "w3c:c3", service: "orders", kind: internal, start: 42, end: 59}.signal(),
		sp{id: "w3c:l1", parent: "w3c:i3", service: "ledger", kind: server, start: 43, end: 58}.signal(),
		sp{id: "w3c:c4", parent: "w3c:s1", service: "orders", kind: client, start: 61, end: 70}.signal(),
		sp{id: "w3c:m1", parent: "w3c:c4", service: "mail", kind: server, start: 62, end: 69}.signal(),
	)
	leaves := map[string]Rule{}
	for _, c := range rec.Calls {
		if c.Served == "" {
			leaves[c.Span] = c.Rule
		}
	}
	want := map[string]Rule{"call:alpha/a1/1": RuleRunnerLeaf, "w3c:c2": RuleClientLeaf}
	if len(leaves) != len(want) || leaves["call:alpha/a1/1"] != RuleRunnerLeaf || leaves["w3c:c2"] != RuleClientLeaf {
		t.Fatalf("leaves %v, want %v", leaves, want)
	}
	runner := bySpans(t, rec, "call:alpha/a1/1", "")
	if runner.Target != "mock-psp" || runner.Named != NamedAddressed || runner.Method != "POST" || runner.Path != "/orders" || runner.Status != 201 {
		t.Fatalf("runner leaf %+v", runner)
	}
	if len(rec.Calls) != 5 {
		t.Fatalf("%d calls: %+v", len(rec.Calls), rec.Calls)
	}
}
