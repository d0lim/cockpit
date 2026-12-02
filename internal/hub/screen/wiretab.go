package screen

import (
	"strings"

	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/hub/api"
	"github.com/d0lim/cockpit/internal/wire"
)

const (
	wireUnread     = "The record cannot be read now."
	wirePending    = "The record is fixed when the run reaches its report."
	wireNotStored  = "The record of the suite was not stored (<state>)."
	wireNotTaken   = "No record of the suite was taken."
	wireNotListed  = "The record does not list it."
	wireStepSilent = "No call was recorded during this step."
	wireFlowSilent = "No call was recorded during this flow."
)

var wireLines = []string{
	callsStepIdle, callsFlowIdle, wireUnread, wirePending, wireNotStored,
	wireNotTaken, wireNotListed, wireStepSilent, wireFlowSilent,
}

type suiteWireRead struct {
	done bool
	view api.WireView
	err  error
}

func (st *state) suiteWire() (api.WireView, error) {
	if !st.suiteMemo.done {
		st.suiteMemo = suiteWireRead{done: true}
		s, err := st.s.d.Reader.WireStanding(st.run.ID)
		switch {
		case err != nil:
			st.suiteMemo.err = err
		case s.State != wire.StateTaken:
			st.suiteMemo.view = api.WireView{WireStanding: s}
		default:
			st.suiteMemo.view, st.suiteMemo.err = st.s.d.Reader.Wire(st.run.ID, api.WireQuery{Take: wire.SuiteTake, Limit: 1})
		}
	}
	return st.suiteMemo.view, st.suiteMemo.err
}

func stepCalls(steps []api.WireStep, flow, step string) (int, bool) {
	n, listed := 0, false
	for _, s := range steps {
		if s.Flow == flow && (step == "" || s.Step == step) {
			n += s.Calls()
			listed = true
		}
	}
	return n, listed
}

func (st *state) wireTab(f contract.FlowSummary, s *contract.FlowStep) *paneTab {
	if !st.run.Wire {
		return nil
	}
	tab := st.wireTabOf(f, s)
	return &tab
}

func (st *state) wireTabOf(f contract.FlowSummary, s *contract.FlowStep) paneTab {
	idle, silent := callsFlowIdle, wireFlowSilent
	if s != nil {
		idle, silent = callsStepIdle, wireStepSilent
	}
	if !ranIn(f, s) {
		return paneTab{why: idle}
	}
	v, err := st.suiteWire()
	switch {
	case err != nil:
		return paneTab{why: wireUnread}
	case v.Status == api.WirePending:
		return paneTab{why: wirePending}
	case v.State != "" && v.State != wire.StateTaken:
		return paneTab{why: strings.Replace(wireNotStored, "<state>", string(v.State), 1)}
	case v.State == "":
		return paneTab{why: wireNotTaken}
	}
	n, listed := stepCalls(v.Steps, f.ID, stepID(s))
	switch {
	case !listed:
		return paneTab{why: wireNotListed}
	case n == 0:
		return paneTab{counted: true, why: silent}
	}
	return paneTab{open: true, counted: true, count: n}
}

func wireTakeTab(v api.WireView, flow, step string) *paneTab {
	n, listed := stepCalls(v.Steps, flow, step)
	return &paneTab{open: true, counted: listed, count: n}
}
