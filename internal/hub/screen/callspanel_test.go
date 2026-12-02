package screen

import (
	"html"
	"strings"
	"testing"
	"time"

	"github.com/d0lim/cockpit/internal/calls"
	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/hub/api"
	"github.com/d0lim/cockpit/internal/wire/wiretest"
)

func TestThePickedTracedCallSaysWhoCalledWhomItsStepItsTieItsNamingAndItsSpan(t *testing.T) {
	f := newFixture(t)
	base := tracedRun(t, f) + "/calls"
	trace := `/runs/` + rid(1) + `/signals/trace?span=`
	cases := []struct {
		call string
		want []string
	}{
		{"2", []string{"orders → ledger", "/entries/{id}", `call-step-lead">in<`, "alpha › a1", "Place an order", ">traced<", "leads to call 1", `data-named="served"`, trace + `w3c%3Ac1&amp;trace=` + rid(1) + `">Open its span<`}},
		{"3", []string{"cockpit-runner → psp-", ">502<", ">exact<", "alpha › a2", `data-named="addressed"`, trace + `call%3Aalpha%2Fa2%2F1&amp;trace=` + rid(1)}},
		{"4", []string{"orders → ledger", "Outside any step", ">background<", "task sweep", `data-named="served"`, trace + `w3c%3Ar1&amp;trace=w3c%3At1`}},
	}
	for _, c := range cases {
		_, _, body := f.get(base + "?scope=outside&call=" + c.call)
		panel := section(t, body, tracedPanelID)
		for _, want := range c.want {
			if !strings.Contains(panel, want) {
				t.Errorf("call %s: the panel lacks %q", c.call, want)
			}
		}
		if strings.Contains(panel, "Headers") || strings.Contains(panel, `aria-label="Request"`) {
			t.Errorf("call %s: the panel shows a header or a body", c.call)
		}
	}
	if len(cases) != 3 {
		t.Fatal("case count")
	}
}

func TestThePickedTracedCallClosesToTheSameSelectionAndScrollsItsRowOnce(t *testing.T) {
	f := newFixture(t)
	base := tracedRun(t, f) + "/calls"
	for _, view := range []string{callViewCalls, callViewSequence, callViewTrace} {
		_, _, body := f.get(base + "?flow=alpha&step=a1&call=2&view=" + view)
		panel := html.UnescapeString(section(t, body, tracedPanelID))
		if !strings.Contains(panel, `class="call-panel"`) || !strings.Contains(panel, "data-panel-close") || strings.Contains(panel, "call=") || !strings.Contains(panel, "view="+view) {
			t.Fatalf("%s: the close link keeps the call or loses the view: %s", view, panel)
		}
		if n := strings.Count(section(t, body, "calls"), `data-scroll-here="call-2"`); n != 1 {
			t.Fatalf("%s: the picked call is marked %d times", view, n)
		}
	}
	_, _, bad := f.get(base + "?call=x")
	_, _, gone := f.get(base + "?call=99")
	if !strings.Contains(bad, "not a call number") || !strings.Contains(gone, "This call cannot be shown: this run has no call 99") {
		t.Fatal("a call the run does not hold reads as a call")
	}
}

func TestTheCallsAndWireScreensLinkToEachOtherAtTheSameSelection(t *testing.T) {
	f := newFixture(t)
	base := tracedRun(t, f, wireRun)
	wiretest.Seed(t, f.runDir(rid(1)), planted)
	_, _, calls := f.get(base + "/calls?flow=alpha&step=a1&view=trace")
	if !strings.Contains(section(t, calls, "calls"), `href="`+base+`/wire?flow=alpha&amp;step=a1&amp;view=trace" data-twin>Open in Wire<`) {
		t.Fatal("the Calls screen of a wire run does not link to Wire at its selection")
	}
	_, _, wire := f.get(base + "/wire?flow=alpha&scope=flow&view=calls")
	if !strings.Contains(section(t, wire, "wire"), `href="`+base+`/calls?flow=alpha&amp;scope=flow&amp;view=calls" data-twin>Open in Calls<`) {
		t.Fatal("the Wire screen does not link to Calls at its selection")
	}
	g := newFixture(t)
	if _, _, plain := g.get(tracedRun(t, g) + "/calls"); strings.Contains(plain, "data-twin") || !strings.Contains(plain, `id="calls"`) {
		t.Fatal("a run without wire links to a Wire screen it does not have")
	}
}

func TestAnUnknownCallerAndAnUnnamedTargetEachGetALifelineOfTheirOwn(t *testing.T) {
	at := func(ms int) time.Time { return tracedT0.Add(time.Duration(ms) * time.Millisecond) }
	v := api.CallsView{
		Targets: []api.CallsTarget{{Name: "orders", Calls: 1}, {Name: "", Calls: 1, Untraced: true}},
		Calls: []api.TracedCall{
			{Seq: 1, Target: "orders", Named: calls.NamedServed, Method: "GET", Path: "/a", Outcome: contract.SpanStatusError, Started: at(0), Finished: at(4), DurationMs: 4, Link: calls.LinkBackground},
			{Seq: 2, Caller: "orders", Named: calls.NamedNone, Method: "GET", Outcome: contract.SpanStatusOK, Started: at(1), Finished: at(2), DurationMs: 1, Link: calls.LinkTraced, Parent: 1},
		},
	}
	m := newCallModel(tracedHeads(v), false, false, nil)
	if got := strings.Join(m.lanes(), ","); got != "unknown caller,orders,unnamed" {
		t.Fatalf("lanes %s", got)
	}
	text := callMermaid(m)
	for _, want := range []string{"participant p0 as unknown caller\n", "participant p2 as unnamed ·\n", "p1->>p2: GET (no path)\n", "p1--xp0: error · 4ms\n", "p2-->>p1: ok · 1ms\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("the Mermaid text lacks %q:\n%s", want, text)
		}
	}
	failed := 0
	for _, p := range callSequence(m, noLinks()).Paths {
		if strings.Contains(p.Class, "wire-failed") {
			failed++
		}
	}
	if failed == 0 || len(newCallModel(tracedHeads(v), true, false, nil).nodes) != 0 {
		t.Fatal("an error without a status is not drawn as failed, or ties=only keeps calls that are not tied")
	}
}
