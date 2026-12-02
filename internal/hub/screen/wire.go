package screen

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/hub/api"
	"github.com/d0lim/cockpit/internal/wire"
)

const (
	wireCallPanelID = "wire-call"
	wireFlowHint    = "Every step of this flow, in the order the calls started."
	wireNoRecord    = "This run kept no wire record: it was submitted without wire, so no flow or step has a Wire tab. Its Calls tab reads the spans its services exported."
)

func wireNotHeld(err error) bool {
	var p *api.Problem
	return errors.As(err, &p) && p.Status == http.StatusNotFound
}

func wireRecorded(st *state) (int, string) {
	if !st.run.Wire {
		return http.StatusNotFound, "This run was submitted without wire, so it has no record of its service calls."
	}
	return http.StatusOK, ""
}

func (st *state) wireQuery() api.WireQuery {
	q := st.query
	offset, _ := strconv.Atoi(q.Get("offset"))
	return api.WireQuery{
		Take: q.Get("take"), Flow: q.Get("flow"), Step: q.Get("step"), Scope: q.Get("scope"),
		Target: q.Get("target"), Offset: max(offset, 0),
	}
}

func (st *state) wireView() (api.WireView, error) {
	return st.s.d.Reader.Wire(st.run.ID, st.wireQuery())
}

type toneLine struct {
	tone Tone
	text string
}

func wireNotes(v api.WireView) []toneLine {
	var out []toneLine
	switch {
	case v.Status == api.WirePending:
		out = append(out, toneLine{ToneInfo, "The record is fixed when the run reaches its report."})
	case v.Status == api.WireNone && v.State == "":
		out = append(out, toneLine{ToneWarn, "This run ended without reaching its report, so no record was taken."})
	}
	if v.State != "" && v.State != wire.StateTaken {
		out = append(out, toneLine{ToneWarn, "The record of the suite was not stored (" + string(v.State) + "): " + v.Detail + "."})
	}
	if v.Discarded {
		out = append(out, toneLine{ToneWarn, "The redaction rescan discarded the report bundle. This record is kept outside it and still opens."})
	}
	if v.Record != nil && v.Record.WithheldCalls > 0 {
		out = append(out, toneLine{ToneWarn, callCount(v.Record.WithheldCalls) + " failed the check that nothing secret remains, so only the caller, target, method, status and times were kept."})
	}
	if v.Record != nil && v.Record.CallsDropped > 0 {
		out = append(out, toneLine{ToneWarn, callCount(v.Record.CallsDropped) + " did not fit the record and are missing from it."})
	}
	if silent := silentRoutes(v.Routes); len(silent) > 0 {
		out = append(out, toneLine{ToneInfo, "No call went through " + strings.Join(silent, ", ") + ". A service reaches a route only through its address variable, so check that its address reads it."})
	}
	return out
}

func silentRoutes(routes []api.WireRouteCalls) []string {
	var out []string
	for _, r := range routes {
		if r.Calls == 0 {
			out = append(out, r.Name+" ("+contract.WireVariable(r.Name)+")")
		}
	}
	return out
}

func (st *state) wireRunNote() (toneLine, bool) {
	if !st.run.Wire {
		return toneLine{ToneIdle, wireNoRecord}, true
	}
	const lead = "This run's service calls passed through the wire recorder. "
	s, err := st.s.d.Reader.WireStanding(st.run.ID)
	switch {
	case err != nil:
		return toneLine{ToneInfo, lead + "Its record cannot be read now."}, true
	case s.Status == api.WirePending:
		return toneLine{ToneInfo, lead + "The record is fixed at the report."}, true
	case s.State == wire.StateTaken:
		return toneLine{ToneInfo, lead + "The record is stored."}, true
	case s.State != "":
		return toneLine{ToneWarn, lead + "The record of the suite is " + string(s.State) + ": " + s.Detail + "."}, true
	case s.Status == api.WireReady:
		return toneLine{ToneInfo, lead + "The takes of its execs are stored."}, true
	}
	return toneLine{ToneWarn, lead + "No record was taken."}, true
}

func wireStepOn(v api.WireView, s api.WireStep) bool {
	return v.Scope == api.WireScopeStep && v.Flow == s.Flow && v.Step == s.Step
}

func (st *state) wireTakeHref(take string) string {
	return st.href(map[string][]string{"take": {take}, "flow": nil, "step": nil, "scope": nil, "target": nil, "offset": nil, "call": nil, "open": nil})
}

func wireTakeOrder(takes []string) []string {
	out := slices.Clone(takes)
	slices.SortStableFunc(out, func(a, b string) int {
		return cmp.Compare(wireTakeRank(a), wireTakeRank(b))
	})
	return out
}

func wireTakeRank(take string) int {
	if take == wire.SuiteTake {
		return 0
	}
	return 1
}

func wireStepHeading(v api.WireView) (string, string) {
	if v.Scope == api.WireScopeOutside {
		return "Outside any step", "Calls that started while no step was running."
	}
	if v.Scope == api.WireScopeFlow {
		return v.Flow, wireFlowHint
	}
	if v.Scope != api.WireScopeStep {
		return "No calls", "This take holds no call."
	}
	at := slices.IndexFunc(v.Steps, func(s api.WireStep) bool { return wireStepOn(v, s) })
	if at < 0 {
		return v.Flow + " › " + v.Step, ""
	}
	s := v.Steps[at]
	return s.Flow + " › " + s.Step, s.Title
}

var wireOutcomes = map[wire.Outcome]string{
	wire.OutcomeAnswered:   "answered",
	wire.OutcomeNoUpstream: "no upstream",
	wire.OutcomeCallerGone: "caller left",
	wire.OutcomeIncomplete: "incomplete",
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

func callStamp(t time.Time) string { return t.Local().Format("01-02 15:04:05.000") }

func wireStepTitles(v api.WireView) map[string]string {
	titles := map[string]string{}
	for _, s := range v.Steps {
		if s.Flow == v.Flow && s.Title != "" {
			titles[s.Step] = s.Title
		}
	}
	return titles
}

func wireList(v api.WireView) callList {
	return callList{
		heads: wireHeads(v.Calls), flow: v.Scope == api.WireScopeFlow, nested: true, titles: wireStepTitles(v),
		total: v.Total, offset: v.Offset, limit: v.Limit,
	}
}
