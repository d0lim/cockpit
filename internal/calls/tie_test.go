package calls

import (
	"strings"
	"testing"
	"time"

	"github.com/d0lim/cockpit/internal/contract"
)

func windowsAB() []contract.Signal {
	return []contract.Signal{step("", "alpha", "a1", 0, 100), step("", "alpha", "a2", 100, 200), step("", "beta", "b1", 300, 400)}
}

func with(sigs ...contract.Signal) Record { return derive(append(windowsAB(), sigs...)...) }

func stepOf(rec Record, c Call) string {
	if c.Step == NoStep {
		return ""
	}
	return rec.Steps[c.Step].Flow + "/" + rec.Steps[c.Step].Step
}

func TestARunnerCallIsExactToTheStepItsCallSpanHangsUnderEvenWhenItStartsLater(t *testing.T) {
	rec := with(runnerCall("", "alpha", "a1", 1, 150, "orders", ""))
	c := only(t, rec)
	if c.Link != LinkExact || !c.Tied || stepOf(rec, c) != "alpha/a1" || len(rec.Steps[0].Calls) != 1 || len(rec.Outside) != 0 {
		t.Fatalf("call %+v", c)
	}
}

func TestARuleFiveCallIsExactInsideAWindowOfItsOwnTraceAndNoneOutsideEveryWindow(t *testing.T) {
	rec := with(
		sp{id: "w3c:s1", parent: "w3c:00f067aa0ba902b7", service: "orders", kind: server, start: 50, end: 60}.signal(),
		sp{id: "w3c:s2", parent: "w3c:00f067aa0ba902b8", service: "orders", kind: server, start: 250, end: 260}.signal(),
	)
	in, out := bySpans(t, rec, "", "w3c:s1"), bySpans(t, rec, "", "w3c:s2")
	if in.Link != LinkExact || !in.Tied || stepOf(rec, in) != "alpha/a1" {
		t.Fatalf("inside %+v", in)
	}
	if out.Link != LinkNone || out.Tied || out.Step != NoStep || len(rec.Outside) != 1 {
		t.Fatalf("outside %+v", out)
	}
}

func TestTiedCallsBelowARunnerCallAreTracedOneLinkDeeperAndStayWithTheStepThatCausedThem(t *testing.T) {
	rec := with(
		runnerCall("", "alpha", "a1", 1, 10, "orders", "00f067aa0ba902b7"),
		sp{id: "w3c:s1", parent: "w3c:00f067aa0ba902b7", service: "orders", kind: server, start: 11, end: 190}.signal(),
		sp{id: "w3c:c1", parent: "w3c:s1", service: "orders", kind: client, start: 20, end: 180}.signal(),
		sp{id: "w3c:l1", parent: "w3c:c1", service: "ledger", kind: server, start: 21, end: 179}.signal(),
		sp{id: "w3c:c2", parent: "w3c:l1", service: "ledger", kind: client, start: 150, end: 170}.signal(),
		sp{id: "w3c:m1", parent: "w3c:c2", service: "mail", kind: server, start: 151, end: 169}.signal(),
	)
	first, second, third := bySpans(t, rec, "call:alpha/a1/1", "w3c:s1"), bySpans(t, rec, "w3c:c1", "w3c:l1"), bySpans(t, rec, "w3c:c2", "w3c:m1")
	if first.Link != LinkExact || first.Depth != 0 || second.Link != LinkTraced || second.Parent != first.Seq || second.Depth != 1 {
		t.Fatalf("first %+v\nsecond %+v", first, second)
	}
	if third.Link != LinkTraced || third.Parent != second.Seq || third.Depth != 2 || !third.Tied || stepOf(rec, third) != "alpha/a1" {
		t.Fatalf("a call that started during a2 belongs to a1: %+v", third)
	}
	if len(rec.Steps[0].Calls) != 3 || len(rec.Steps[1].Calls) != 0 {
		t.Fatalf("steps %+v", rec.Steps)
	}
}

func TestACallUnderARootNoCallStartedIsBackgroundUnderTheWindowItRanIn(t *testing.T) {
	long := "task " + strings.Repeat("scan", 40)
	rec := with(
		sp{trace: "w3c:t1", id: "w3c:r1", service: "orders", name: long, start: 120, end: 140}.signal(),
		sp{trace: "w3c:t1", id: "w3c:l1", parent: "w3c:r1", service: "ledger", start: 121, end: 130}.signal(),
		sp{trace: "w3c:t2", id: "w3c:r2", service: "orders", name: "task late", start: 250, end: 260}.signal(),
		sp{trace: "w3c:t2", id: "w3c:l2", parent: "w3c:r2", service: "ledger", start: 251, end: 255}.signal(),
		sp{trace: "w3c:t3", id: "w3c:h1", service: "payments", kind: server, name: "POST /hook", start: 310, end: 320}.signal(),
	)
	in, out, hook := bySpans(t, rec, "w3c:r1", "w3c:l1"), bySpans(t, rec, "w3c:r2", "w3c:l2"), bySpans(t, rec, "", "w3c:h1")
	if in.Link != LinkBackground || in.Tied || in.Root != long[:120] || stepOf(rec, in) != "alpha/a2" {
		t.Fatalf("inside %+v", in)
	}
	if out.Link != LinkBackground || out.Root != "task late" || out.Step != NoStep {
		t.Fatalf("outside %+v", out)
	}
	if hook.Rule != RuleUnknownCaller || hook.Link != LinkBackground || hook.Root != "POST /hook" || stepOf(rec, hook) != "beta/b1" {
		t.Fatalf("a rule six root is background: %+v", hook)
	}
}

func TestABrokenChainIsTimeInsideAWindowCutToTheMillisecondAndNoneOutside(t *testing.T) {
	broken := func(id string, start time.Duration) []contract.Signal {
		root := sp{trace: "w3c:" + id, id: "w3c:o" + id, parent: "w3c:gone", service: "orders"}.signal()
		root.Span.Start = base.Add(start).Format(time.RFC3339Nano)
		child := sp{trace: "w3c:" + id, id: "w3c:l" + id, parent: "w3c:o" + id, service: "ledger"}.signal()
		child.Span.Start = root.Span.Start
		return []contract.Signal{root, child}
	}
	var sigs []contract.Signal
	sigs = append(sigs, broken("1", 50*time.Millisecond)...)
	sigs = append(sigs, broken("2", 400*time.Millisecond+400*time.Microsecond)...)
	sigs = append(sigs, broken("3", 401*time.Millisecond)...)
	rec := with(sigs...)
	for id, want := range map[string]string{"1": "alpha/a1", "2": "beta/b1", "3": ""} {
		c := bySpans(t, rec, "w3c:o"+id, "w3c:l"+id)
		link := LinkTime
		if want == "" {
			link = LinkNone
		}
		if c.Link != link || stepOf(rec, c) != want || c.Tied {
			t.Errorf("call %s: %+v", id, c)
		}
	}
}

func TestATracedCallBelowAnUntiedParentTakesTheParentStepOnlyOutsideEveryWindow(t *testing.T) {
	rec := with(
		sp{trace: "w3c:t1", id: "w3c:r1", service: "orders", name: "task", start: 120, end: 400}.signal(),
		sp{trace: "w3c:t1", id: "w3c:l1", parent: "w3c:r1", service: "ledger", start: 121, end: 399}.signal(),
		sp{trace: "w3c:t1", id: "w3c:c1", parent: "w3c:l1", service: "ledger", kind: client, start: 250, end: 260}.signal(),
		sp{trace: "w3c:t1", id: "w3c:m1", parent: "w3c:c1", service: "mail", start: 251, end: 259}.signal(),
		sp{trace: "w3c:t1", id: "w3c:c2", parent: "w3c:l1", service: "ledger", kind: client, start: 350, end: 360}.signal(),
		sp{trace: "w3c:t1", id: "w3c:p2", parent: "w3c:c2", service: "payments", start: 351, end: 359}.signal(),
	)
	parent, outside, inside := bySpans(t, rec, "w3c:r1", "w3c:l1"), bySpans(t, rec, "w3c:c1", "w3c:m1"), bySpans(t, rec, "w3c:c2", "w3c:p2")
	if outside.Link != LinkTraced || outside.Parent != parent.Seq || outside.Tied || outside.Depth != 0 || stepOf(rec, outside) != "alpha/a2" {
		t.Fatalf("outside every window %+v", outside)
	}
	if inside.Link != LinkTraced || inside.Parent != parent.Seq || stepOf(rec, inside) != "beta/b1" {
		t.Fatalf("inside a window %+v", inside)
	}
}

func TestAWalkThatComesBackToASpanItPassedBreaksThere(t *testing.T) {
	rec := with(
		sp{trace: "w3c:t1", id: "w3c:a", parent: "w3c:b", service: "orders", start: 50, end: 60}.signal(),
		sp{trace: "w3c:t1", id: "w3c:b", parent: "w3c:a", service: "orders", start: 50, end: 60}.signal(),
		sp{trace: "w3c:t1", id: "w3c:l", parent: "w3c:a", service: "ledger", start: 51, end: 59}.signal(),
	)
	if c := bySpans(t, rec, "w3c:a", "w3c:l"); c.Link != LinkTime || stepOf(rec, c) != "alpha/a1" {
		t.Fatalf("call %+v", c)
	}
}

func TestTwoCallsWhoseSpanChainsLeadToEachOtherBreakWhereTheSecondWalkComesBack(t *testing.T) {
	cycle := []contract.Signal{
		sp{trace: "w3c:t1", id: "w3c:a", parent: "w3c:b", service: "orders", start: 50, end: 60}.signal(),
		sp{trace: "w3c:t1", id: "w3c:b", parent: "w3c:a", service: "ledger", start: 50, end: 60}.signal(),
	}
	before := derive(cycle...)
	first, second := bySpans(t, before, "w3c:a", "w3c:b"), bySpans(t, before, "w3c:b", "w3c:a")
	if first.Link != LinkTraced || first.Parent != second.Seq || first.Step != NoStep || second.Link != LinkNone || second.Parent != 0 || second.Step != NoStep {
		t.Fatalf("before the report: first %+v, second %+v", first, second)
	}
	rec := with(cycle...)
	first, second = bySpans(t, rec, "w3c:a", "w3c:b"), bySpans(t, rec, "w3c:b", "w3c:a")
	if first.Link != LinkTraced || first.Parent != second.Seq || stepOf(rec, first) != "alpha/a1" || second.Link != LinkTime || second.Parent != 0 || stepOf(rec, second) != "alpha/a1" {
		t.Fatalf("inside a window: first %+v, second %+v", first, second)
	}
}

func TestTheEarliestOfSeveralCallsIntoOneConsumerIsTheParent(t *testing.T) {
	rec := with(
		sp{trace: "w3c:t1", id: "w3c:p1", service: "orders", kind: producer, start: 10, end: 11}.signal(),
		sp{trace: "w3c:t1", id: "w3c:p2", service: "payments", kind: producer, start: 12, end: 13}.signal(),
		sp{trace: "w3c:t2", id: "w3c:q1", service: "ledger", kind: consumer, start: 30, end: 60, links: []contract.SpanLink{{TraceID: "w3c:t1", SpanID: "w3c:p2"}, {TraceID: "w3c:t1", SpanID: "w3c:p1"}}}.signal(),
		sp{trace: "w3c:t2", id: "w3c:c1", parent: "w3c:q1", service: "ledger", kind: client, start: 40, end: 50}.signal(),
		sp{trace: "w3c:t2", id: "w3c:m1", parent: "w3c:c1", service: "mail", kind: server, start: 41, end: 49}.signal(),
	)
	first := bySpans(t, rec, "w3c:p1", "w3c:q1")
	if c := bySpans(t, rec, "w3c:c1", "w3c:m1"); c.Link != LinkTraced || c.Parent != first.Seq || first.Seq != 1 {
		t.Fatalf("call %+v, first %+v", c, first)
	}
}

func TestACallAtTheBoundaryOfTwoWindowsCountsUnderTheOneThatStartedLast(t *testing.T) {
	rec := with(sp{trace: "w3c:t1", id: "w3c:o1", parent: "w3c:gone", service: "orders", start: 100, end: 110}.signal(),
		sp{trace: "w3c:t1", id: "w3c:l1", parent: "w3c:o1", service: "ledger", start: 100, end: 109}.signal())
	if c := only(t, rec); c.Link != LinkTime || stepOf(rec, c) != "alpha/a2" {
		t.Fatalf("call %+v", c)
	}
}
