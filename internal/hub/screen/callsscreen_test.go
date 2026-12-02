package screen

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/hub/lifecycle"
	"github.com/d0lim/cockpit/internal/hub/sse"
)

func TestTheCallsScreenOpensOnTheFailedStepAndCountsEachStepThatRan(t *testing.T) {
	f := newFixture(t)
	base := tracedRun(t, f) + "/calls"
	status, _, body := f.get(base + "?view=calls")
	region := section(t, body, "calls")
	if status != http.StatusOK || strings.Join(rowSeqs(region), ",") != "3" {
		t.Fatalf("%d rows %v", status, rowSeqs(region))
	}
	for _, want := range []string{`Place an order</span> <span class="tree-meta">2 calls<`, `Pay the order</span> <span class="tree-meta">1 call<`, `Outside any step</span> <span class="tree-meta">1<`, `title="2 calls in this run">ledger<`, "Calls 1 to 1 of 1"} {
		if !strings.Contains(region, want) {
			t.Errorf("the region lacks %q", want)
		}
	}
	if strings.Contains(region, "Ship the order") || strings.Contains(region, `id="`+tracedPanelID+`"`) {
		t.Fatal("the tree lists a step that did not run, or the picked call sits inside the region")
	}
	_, _, quiet := f.get(base + "?flow=beta&step=b1&view=calls")
	if region := section(t, quiet, "calls"); !strings.Contains(region, `Quiet step</span> <span class="tree-meta">no calls<`) || !strings.Contains(region, "No calls here.") {
		t.Fatal("a step that ran without a traced call does not say so")
	}
}

func TestATracedFlowNestsTheTracedCallUnderItsRunnerCallAndBackgroundWorkStandsApart(t *testing.T) {
	f := newFixture(t)
	base := tracedRun(t, f) + "/calls"
	_, _, flow := f.get(base + "?flow=alpha&scope=flow&view=calls")
	region := section(t, flow, "calls")
	if got := strings.Join(rowSeqs(region), ","); got != "1,2,3" {
		t.Fatalf("flow rows %s", got)
	}
	for _, want := range []string{`data-seq="2" data-link="traced" data-depth="1"`, "pl-4", "step a1 · Place an order", "step a2 · Pay the order"} {
		if !strings.Contains(region, want) {
			t.Errorf("the flow lacks %q", want)
		}
	}
	_, _, outside := f.get(base + "?scope=outside&view=calls")
	region = section(t, outside, "calls")
	if strings.Join(rowSeqs(region), ",") != "4" || !strings.Contains(region, ">background</span>") || !strings.Contains(region, "not tied to it") {
		t.Fatalf("outside rows %v", rowSeqs(region))
	}
	_, _, all := f.get(base + "?scope=outside")
	_, _, tied := f.get(base + "?scope=outside&ties=only")
	if !strings.Contains(section(t, all, "calls"), `data-seq="4"`) || strings.Contains(section(t, tied, "calls"), `data-seq="4"`) {
		t.Fatal("ties=only keeps the background call, or the canary diagram lacks it")
	}
}

func TestATargetFilterNarrowsTheCallsAndAnUnknownTargetSaysSo(t *testing.T) {
	f := newFixture(t)
	base := tracedRun(t, f) + "/calls"
	_, _, body := f.get(base + "?flow=alpha&scope=flow&target=ledger&view=calls")
	region := section(t, body, "calls")
	if strings.Join(rowSeqs(region), ",") != "2" || !strings.Contains(region, `class="pill pill-on" hx-swap="innerHTML show:none" title="2 calls in this run">ledger<`) {
		t.Fatalf("filtered rows %v", rowSeqs(region))
	}
	status, _, ghost := f.get(base + "?target=ghost")
	if status != http.StatusOK || !strings.Contains(section(t, ghost, "calls"), "No call is listed here: this run has no such target.") {
		t.Fatalf("an unknown target: %d", status)
	}
}

func TestBeforeTheReportEveryCallIsListedAsNotTiedYetAndNewSpansRedrawTheRegion(t *testing.T) {
	f := newFixture(t)
	f.seed(runMeta(1, lifecycle.State{Phase: lifecycle.Testing, Env: lifecycle.EnvUp}, doneUp))
	writeTracedSuite(t, f)
	f.signals.add(tracedServiceSpans()[:3]...)
	path := "/runs/" + rid(1) + "/calls?flow=alpha&step=a1&view=calls"
	status, _, body := f.get(path)
	region := section(t, body, "calls")
	if status != http.StatusOK || strings.Join(rowSeqs(region), ",") != "1,2" {
		t.Fatalf("%d rows %v", status, rowSeqs(region))
	}
	for _, want := range []string{">" + tracedUntied + "<", "The calls are not tied to steps yet", "cockpit-runner → orders"} {
		if !strings.Contains(region, want) {
			t.Errorf("the region lacks %q", want)
		}
	}
	if strings.Contains(region, "calls</span>") || strings.Contains(region, "no calls") {
		t.Fatal("a step carries a count before the report")
	}
	screen, err := f.sc.Resolve(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	f.signals.add(tracedServiceSpans()[3:]...)
	raw, err := screen.Render(context.Background(), []string{"calls"})
	if err != nil || strings.Join(rowSeqs(string(raw)), ",") != "1,2,3" {
		t.Fatalf("the redrawn region holds %v: %v", rowSeqs(string(raw)), err)
	}
}

func TestTheCallsRegionSaysWhyWhenTheSpansCannotBeRead(t *testing.T) {
	cases := []struct {
		name string
		set  func(*fakeSignals)
		want string
	}{
		{"refused", func(s *fakeSignals) { s.refused = true }, callsRefused},
		{"destroyed without a frozen copy", func(s *fakeSignals) { s.destroyed = true }, callsUnread},
	}
	for _, c := range cases {
		f := newFixture(t)
		base := tracedRun(t, f) + "/calls"
		c.set(f.signals)
		status, _, body := f.get(base)
		region := section(t, body, "calls")
		if status != http.StatusOK || !strings.Contains(region, c.want) || strings.Contains(region, "<svg") {
			t.Errorf("%s: %d, the region lacks %q or draws calls", c.name, status, c.want)
		}
	}
	if len(cases) != 2 {
		t.Fatal("case count")
	}
	f := newFixture(t)
	if _, _, body := f.get(tracedRun(t, f) + "/calls"); !strings.Contains(section(t, body, "calls"), "<svg") {
		t.Fatal("canary: a readable stream draws its calls")
	}
}

func TestEveryNoteOfTheCallsSaysOneFactWhenItHolds(t *testing.T) {
	f := newFixture(t)
	base := tracedRun(t, f) + "/calls"
	_, _, plain := f.get(base)
	if n := strings.Count(section(t, plain, "calls"), "data-calls-note"); n != 1 {
		t.Fatalf("a tied run with one untraced target holds %d notes", n)
	}
	f.signals.add(serviceSpan("w3c:t9", "w3c:k1", "", "mail", "send", "", 500, 510, nil))
	_, _, kindless := f.get(base)
	if !strings.Contains(kindless, "1 of 6 service spans carry no kind") {
		t.Fatal("a kindless span is not noted")
	}
	g := newFixture(t)
	g.seed(runMeta(1, lifecycle.State{Phase: lifecycle.Done, Env: lifecycle.EnvUp, Verdict: lifecycle.VerdictError}, doneUp))
	writeTracedSuite(t, g)
	g.signals.add(tracedServiceSpans()...)
	_, _, untied := g.get("/runs/" + rid(1) + "/calls")
	if !strings.Contains(untied, "holds no step span of the runner") || strings.Contains(untied, tracedUntied) {
		t.Fatal("a run that ended without runner spans does not say its calls are not tied")
	}
}

func TestThePickedCallPanelIsRedrawnWithTheCallsWhenAnEarlierSpanMovesTheNumbers(t *testing.T) {
	f := newFixture(t)
	f.seed(runMeta(1, lifecycle.State{Phase: lifecycle.Testing, Env: lifecycle.EnvUp}, doneUp))
	writeTracedSuite(t, f)
	f.signals.add(tracedServiceSpans()[:3]...)
	path := "/runs/" + rid(1) + "/calls?call=2&view=calls"
	_, _, body := f.get(path)
	if panel := section(t, body, tracedPanelID); !strings.Contains(panel, "orders → ledger") {
		t.Fatalf("canary: call 2 is the call from orders to ledger: %s", panel)
	}
	screen, err := f.sc.Resolve(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(screen.Signals, tracedPanelID) || !slices.Contains(screen.Touches[sse.KindRuns], tracedPanelID) {
		t.Fatalf("the panel is not redrawn on new signals and run changes: %+v", screen)
	}
	f.signals.add(serviceSpan("w3c:t2", "w3c:k1", "", "billing", "GET", contract.SpanKindClient, 5, 8, contract.Attrs{"server.address": "mail"}))
	raw, err := screen.Render(context.Background(), []string{"calls", tracedPanelID})
	if err != nil {
		t.Fatal(err)
	}
	panel := section(t, string(raw), tracedPanelID)
	if !strings.Contains(panel, "cockpit-runner → orders") || strings.Contains(panel, "orders → ledger") || !strings.Contains(string(raw), `data-scroll-here="call-2"`) {
		t.Fatalf("after the numbers moved, the panel should describe the new call 2: %s", panel)
	}
	_, _, plain := f.get("/runs/" + rid(1) + "/calls")
	if !strings.Contains(plain, `<section id="`+tracedPanelID+`" hidden></section>`) {
		t.Fatal("without a picked call the page should still hold the panel region for a redraw to target")
	}
}
