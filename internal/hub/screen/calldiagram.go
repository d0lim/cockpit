package screen

import (
	"slices"
	"strconv"

	"github.com/d0lim/cockpit/internal/hub/api"
)

func (st *state) callViewName() string {
	if name := st.query.Get("view"); slices.Contains(callViewNames, name) {
		return name
	}
	return callViewSequence
}

func (st *state) callViewHref(name string) string {
	return st.href(map[string][]string{"view": {name}})
}

func (st *state) callTiedOnly() bool { return st.query.Get("ties") == callTiesOnly }

func (st *state) callTiesHref(only bool) string {
	set := map[string][]string{"ties": nil, "open": nil}
	if only {
		set["ties"] = []string{callTiesOnly}
	}
	return st.href(set)
}

func (st *state) callFlowHref(flow string) string {
	return st.href(map[string][]string{"scope": {api.WireScopeFlow}, "flow": {flow}, "step": nil, "offset": nil, "call": nil, "open": nil})
}

func (st *state) callOpened() map[int64]bool {
	open := map[int64]bool{}
	for _, raw := range st.query["open"] {
		if seq, err := strconv.ParseInt(raw, 10, 64); err == nil {
			open[seq] = true
		}
	}
	return open
}

func (st *state) callUnfoldHref(seq int64) string {
	open := append(slices.Clone(st.query["open"]), itoa64(seq))
	return st.href(map[string][]string{"open": open})
}

func (st *state) callModel(v api.WireView) callModel {
	m := newCallModel(v.Calls, st.callTiedOnly(), v.Scope == api.WireScopeFlow, st.callOpened())
	m.titles = wireStepTitles(v)
	return m
}

func wireStepTitles(v api.WireView) map[string]string {
	titles := map[string]string{}
	for _, s := range v.Steps {
		if s.Flow == v.Flow && s.Title != "" {
			titles[s.Step] = s.Title
		}
	}
	return titles
}

func (st *state) callLinks() callLinks {
	picked, _ := strconv.ParseInt(st.query.Get("call"), 10, 64)
	return callLinks{picked: picked, call: st.callPickHref, unfold: st.callUnfoldHref}
}

func (st *state) callScene(v api.WireView) callScene {
	if st.callViewName() == callViewTrace {
		return callTrace(st.callModel(v), st.callLinks())
	}
	return callSequence(st.callModel(v), st.callLinks())
}

func callViewLabel(name string) string {
	switch name {
	case callViewTrace:
		return "Trace"
	case callViewCalls:
		return "Calls"
	}
	return "Sequence"
}
