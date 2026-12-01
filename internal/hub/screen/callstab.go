package screen

import (
	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/hub/api"
)

const (
	callsStepIdle   = "This step did not run, so it made no call."
	callsFlowIdle   = "This flow did not run, so it made no call."
	callsPending    = "Calls are tied to steps when the run reaches its report."
	callsRefused    = "Signal reads are refused for this run."
	callsUnread     = "The spans cannot be read now."
	callsNoSpans    = "No service exported a span in this run."
	callsNotListed  = "The runner's spans do not list it."
	callsStepSilent = "No call was traced during this step."
	callsFlowSilent = "No call was traced during this flow."
)

var callsLines = []string{
	callsStepIdle, callsFlowIdle, callsPending, callsRefused, callsUnread,
	callsNoSpans, callsNotListed, callsStepSilent, callsFlowSilent,
}

type paneTab struct {
	open    bool
	counted bool
	count   int
	why     string
}

type paneTabSet struct {
	calls paneTab
	wire  *paneTab
}

func (t paneTabSet) wireWhy() string {
	if t.wire == nil || t.wire.open || !t.calls.open && t.wire.why == t.calls.why {
		return ""
	}
	return t.wire.why
}

func (st *state) paneTabsOf(f contract.FlowSummary, s *contract.FlowStep) paneTabSet {
	return paneTabSet{calls: st.callsTab(f, s), wire: st.wireTab(f, s)}
}

type tracedRead struct {
	done bool
	view api.CallsView
	err  error
}

func (st *state) tracedSteps() (api.CallsView, error) {
	if !st.tracedMemo.done {
		st.tracedMemo = tracedRead{done: true}
		st.tracedMemo.view, st.tracedMemo.err = st.s.d.Reader.Calls(st.run.ID, api.CallsQuery{Limit: 1})
	}
	return st.tracedMemo.view, st.tracedMemo.err
}

func tracedCalls(steps []api.CallsStep, flow, step string) (int, bool) {
	n, listed := 0, false
	for _, s := range steps {
		if s.Flow == flow && (step == "" || s.Step == step) {
			n += tracedStepCount(s)
			listed = true
		}
	}
	return n, listed
}

func tracedTab(v api.CallsView, flow, step string) paneTab {
	n, listed := tracedCalls(v.Steps, flow, step)
	return paneTab{open: true, counted: listed, count: n}
}

func (st *state) callsTab(f contract.FlowSummary, s *contract.FlowStep) paneTab {
	idle, silent := callsFlowIdle, callsFlowSilent
	if s != nil {
		idle, silent = callsStepIdle, callsStepSilent
	}
	if !ranIn(f, s) {
		return paneTab{why: idle}
	}
	if isPending(*st.run) {
		return paneTab{why: callsPending}
	}
	v, err := st.tracedSteps()
	switch {
	case err != nil:
		return paneTab{why: tracedUnreadLine(err)}
	case v.Spans == 0:
		return paneTab{why: callsNoSpans}
	}
	n, listed := tracedCalls(v.Steps, f.ID, stepID(s))
	switch {
	case !listed:
		return paneTab{why: callsNotListed}
	case n == 0:
		return paneTab{counted: true, why: silent}
	}
	return paneTab{open: true, counted: true, count: n}
}

func (st *state) stepCallsNote(f contract.FlowSummary, s contract.FlowStep) string {
	if tab := st.callsTab(f, &s); tab.counted {
		return callsShort(tab.count)
	}
	return ""
}

func (st *state) suiteStep(flow, step string) (*contract.FlowSummary, *contract.FlowStep) {
	f := findFlow(st.treeFlows(), flow)
	if f == nil {
		return nil, nil
	}
	return f, pickedStep(*f, step)
}
