package screen

import (
	"html"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/hub/lifecycle"
)

const tracedTabTitle = `class="subtab" title="Which service called which, read from the spans the services exported">Calls <span class="subtab-count">`

func TestTheCallsTabCountsTheTracedCallsOfWhatRanAndSaysWhyItIsNotALinkOtherwise(t *testing.T) {
	f := newFixture(t)
	base := tracedRun(t, f)
	cases := []struct{ path, want, absent string }{
		{base + "/report/alpha?step=a1", `/calls?flow=alpha&amp;step=a1" ` + tracedTabTitle + `2</span>`, "data-calls-why"},
		{base + "/report/alpha", `/calls?flow=alpha&amp;scope=flow" ` + tracedTabTitle + `3</span>`, "data-calls-why"},
		{base + "/report/alpha?step=a3", `aria-disabled="true" title="` + callsStepIdle + `">Calls<`, "/calls?flow=alpha&amp;step=a3"},
		{base + "/report/beta?step=b1", `aria-disabled="true" title="` + callsStepSilent + `">Calls<`, "/calls?flow=beta"},
		{base + "/report/beta", `aria-disabled="true" title="` + callsFlowSilent + `">Calls<`, "/calls?flow=beta"},
	}
	for _, c := range cases {
		_, _, body := f.get(c.path)
		region := section(t, body, "flow")
		if !strings.Contains(region, c.want) || strings.Contains(region, c.absent) || strings.Contains(region, ">Wire<") {
			t.Errorf("%s: lacks %q, or holds %q or a Wire tab", c.path, c.want, c.absent)
		}
	}
	if len(cases) != 5 {
		t.Fatal("case count")
	}
	_, _, page := f.get(base + "/report/alpha")
	steps := section(t, page, "flow")
	if !strings.Contains(steps, `<span class="text-fg">2 calls</span>`) || !strings.Contains(steps, `<span class="text-fg">1 call</span>`) || strings.Count(steps, `<span class="text-fg">`) != 2 {
		t.Fatal("the Steps pane does not count the traced calls of each step that ran, and only those")
	}
}

func TestTheCallsTabSaysWhyWhenTheStreamCannotTieACallToTheStep(t *testing.T) {
	cases := []struct {
		name string
		make func(*testing.T, *fixture) string
		want string
	}{
		{"no service span", func(t *testing.T, f *fixture) string {
			finished(f)
			writeRunner(t, f.runDir(rid(1)), "boom")
			return "/runs/" + rid(1)
		}, callsNoSpans},
		{"reads refused", func(t *testing.T, f *fixture) string { base := tracedRun(t, f); f.signals.refused = true; return base }, callsRefused},
		{"no runner spans", func(t *testing.T, f *fixture) string {
			f.seed(runMeta(1, lifecycle.State{Phase: lifecycle.Done, Env: lifecycle.EnvUp, Verdict: lifecycle.VerdictError}, doneUp))
			writeTracedSuite(t, f)
			f.signals.add(tracedServiceSpans()...)
			return "/runs/" + rid(1)
		}, callsNotListed},
		{"before the report", func(t *testing.T, f *fixture) string {
			base := tracedRun(t, f)
			f.seed(runMeta(1, lifecycle.State{Phase: lifecycle.Testing, Env: lifecycle.EnvUp}, doneUp))
			return base
		}, callsPending},
	}
	for _, c := range cases {
		f := newFixture(t)
		base := c.make(t, f)
		_, _, body := f.get(base + "/report/alpha?step=a1")
		region, want := section(t, body, "flow"), html.EscapeString(c.want)
		if !strings.Contains(region, `aria-disabled="true" title="`+want+`">Calls<`) || !strings.Contains(region, `data-calls-why title="`+want+`"`) {
			t.Errorf("%s: the Calls tab does not say %q", c.name, c.want)
		}
	}
	if len(cases) != 4 {
		t.Fatal("case count")
	}
}

func TestTwoTabsThatCannotOpenEachShowTheirLineAndASharedLineShowsOnce(t *testing.T) {
	f := newFixture(t)
	base := tracedRun(t, f, wireRun)
	f.seed(runMeta(1, lifecycle.State{Phase: lifecycle.Testing, Env: lifecycle.EnvUp}, doneUp, wireRun))
	_, _, live := f.get(base + "/report/alpha?step=a1")
	region := section(t, live, "flow")
	if !strings.Contains(region, `data-calls-why title="`+callsPending+`"`) || !strings.Contains(region, `data-wire-why title="`+wirePending+`"`) {
		t.Fatal("a testing run does not say why each tab cannot open")
	}
	if calls, wire := strings.Index(region, "data-calls-why"), strings.Index(region, "data-wire-why"); calls > wire {
		t.Fatal("the Wire line comes before the Calls line")
	}
	_, _, skipped := f.get(base + "/report/alpha?step=a3")
	region = section(t, skipped, "flow")
	if strings.Count(region, callsStepIdle+"</span>") != 1 || strings.Contains(region, "data-wire-why") || !strings.Contains(region, `aria-disabled="true" title="`+callsStepIdle+`">Wire<`) {
		t.Fatal("a line both tabs give is not shown once")
	}
}
