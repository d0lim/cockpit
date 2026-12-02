package screen

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/d0lim/cockpit/internal/calls"
	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/hub/api"
	"github.com/d0lim/cockpit/internal/wire"
)

const (
	tracedPanelID  = "traced-call"
	tracedNoPath   = "(no path)"
	tracedUnknown  = "unknown caller"
	tracedUnnamed  = "unnamed"
	tracedUntied   = "Not tied to steps yet"
	tracedUntiedOf = "Every call so far. The runner's step spans arrive with the report."
)

var tracedNamings = map[calls.Naming]string{
	calls.NamedServed:    "the service that served it",
	calls.NamedAlias:     "the service that served other calls to the same address",
	calls.NamedAddressed: "the address its caller used, because no span served it",
	calls.NamedNone:      "nothing, because its caller's span holds no address",
}

func (st *state) tracedQuery() api.CallsQuery {
	q := st.query
	offset, _ := strconv.Atoi(q.Get("offset"))
	out := api.CallsQuery{Target: q.Get("target"), Offset: max(offset, 0)}
	if !isPending(*st.run) {
		out.Flow, out.Step, out.Scope = q.Get("flow"), q.Get("step"), q.Get("scope")
	}
	return out
}

func (st *state) tracedView() (api.CallsView, error) {
	return st.s.d.Reader.Calls(st.run.ID, st.tracedQuery())
}

func (st *state) tracedCall() (*api.TracedCallView, error) {
	seq, err := strconv.ParseInt(st.query.Get("call"), 10, 64)
	if err != nil {
		return nil, nil
	}
	view, err := st.s.d.Reader.TracedCall(st.run.ID, seq)
	if err != nil {
		return nil, err
	}
	return &view, nil
}

func (st *state) tracedNotHeld(err error) bool {
	var p *api.Problem
	q := st.tracedQuery()
	picked := q.Flow != "" || q.Step != "" || q.Scope != "" || q.Target != ""
	return picked && errors.As(err, &p) && (p.Status == http.StatusNotFound || p.Status == http.StatusBadRequest)
}

func tracedRefused(err error) bool {
	var p *api.Problem
	return errors.As(err, &p) && p.Code == api.CodeReadRefused
}

func tracedUnreadLine(err error) string {
	if tracedRefused(err) {
		return callsRefused
	}
	return callsUnread
}

func headOfTraced(c api.TracedCall, untraced bool) callHead {
	out := callHead{
		Seq: c.Seq, Caller: orElse(c.Caller, tracedUnknown), Target: orElse(c.Target, tracedUnnamed), Method: c.Method, Path: c.Path, NoPath: tracedNoPath,
		Status: c.Status, Word: string(c.Outcome), Failed: c.Status >= 400 || c.Status == 0 && c.Outcome == contract.SpanStatusError,
		Open: c.Finished.IsZero(), Tied: c.Link == calls.LinkExact || c.Depth > 0, Untraced: untraced,
		Started: c.Started, Finished: c.Finished, DurationMs: c.DurationMs,
		Link: wire.LinkKind(c.Link), Parent: c.Parent, Root: c.Root, Step: c.Step, Depth: c.Depth,
	}
	if c.Status != 0 && c.Outcome != contract.SpanStatusOK {
		out.Note = string(c.Outcome)
	}
	return out
}

func tracedHeads(v api.CallsView) []callHead {
	untraced := map[string]bool{}
	for _, t := range v.Targets {
		untraced[t.Name] = t.Untraced
	}
	out := make([]callHead, len(v.Calls))
	for i, c := range v.Calls {
		out[i] = headOfTraced(c, untraced[c.Target])
	}
	return out
}

func tracedStepCount(s api.CallsStep) int { return s.Exact + s.Traced + s.Background + s.Time }

func tracedList(v api.CallsView) callList {
	titles := map[string]string{}
	for _, s := range v.Steps {
		if s.Flow == v.Flow && s.Title != "" {
			titles[s.Step] = s.Title
		}
	}
	return callList{heads: tracedHeads(v), flow: v.Scope == api.WireScopeFlow, titles: titles, total: v.Total, offset: v.Offset, limit: v.Limit}
}

func (st *state) tracedPick(v api.CallsView) treePick {
	if isPending(*st.run) {
		return treePick{st.query.Get("flow"), st.query.Get("step")}
	}
	return scopePick(v.Scope, v.Flow, v.Step)
}

func ranFlows(flows []contract.FlowSummary) []contract.FlowSummary {
	out := make([]contract.FlowSummary, len(flows))
	for i, f := range flows {
		out[i] = f
		out[i].StepList = nil
		for _, s := range f.StepList {
			if s.Status != contract.StepStatusSkipped {
				out[i].StepList = append(out[i].StepList, s)
			}
		}
	}
	return out
}

func (st *state) tracedTree(v api.CallsView, pick treePick) flowTree {
	counts := map[treePick]int{}
	for _, s := range v.Steps {
		counts[treePick{s.Flow, s.Step}] = tracedStepCount(s)
	}
	t := buildTree(ranFlows(st.treeFlows()), st.only(), pick, treeLinks{
		flow: st.callFlowHref, step: st.callStepHref, filter: st.onlyHref,
		meta: func(flow string, s contract.FlowStep) string {
			n, listed := counts[treePick{flow, s.ID}]
			if !v.Tied || !listed {
				return ""
			}
			return callsShort(n)
		},
	})
	t.outside = &treeOutside{href: st.callOutsideHref(), calls: v.Outside, on: !isPending(*st.run) && v.Scope == api.WireScopeOutside}
	return t
}

func tracedNotes(v api.CallsView, pending bool) []toneLine {
	var out []toneLine
	if v.Source == api.SourceBundle {
		out = append(out, toneLine{ToneInfo, "The calls are read from the report bundle's frozen copy of the signals."})
	}
	switch {
	case !v.Tied && pending:
		out = append(out, toneLine{ToneInfo, "The calls are not tied to steps yet: the runner's step spans arrive with the report."})
	case !v.Tied:
		out = append(out, toneLine{ToneWarn, "The stream holds no step span of the runner, so the calls are not tied to steps."})
	}
	if v.Kindless > 0 {
		out = append(out, toneLine{ToneWarn, itoa(v.Kindless) + " of " + itoa(v.Spans) + " service spans carry no kind, so where they are, a call to a service that exports nothing and a call from an unknown caller are missing."})
	}
	if v.Dropped > 0 {
		out = append(out, toneLine{ToneWarn, "The OTLP quota dropped " + strconv.FormatInt(v.Dropped, 10) + " service records, so some calls may miss a side."})
	}
	if v.Capped {
		out = append(out, toneLine{ToneWarn, "The calls stop at the cache's 200,000 spans: later spans were not read."})
	}
	var untraced []string
	for _, t := range v.Targets {
		if t.Untraced {
			untraced = append(untraced, orElse(t.Name, tracedUnnamed))
		}
	}
	if len(untraced) > 0 {
		out = append(out, toneLine{ToneInfo, "No span served the calls to " + strings.Join(untraced, ", ") + ", so each is named by the address its callers used."})
	}
	return out
}

func tracedTargetLabel(t api.CallsTarget) string {
	label := orElse(t.Name, tracedUnnamed)
	if t.Untraced {
		label += " ·"
	}
	return label
}

func tracedTargetTitle(t api.CallsTarget) string {
	title := callCount(t.Calls) + " in this run"
	if t.Untraced {
		title += ", untraced: no span served them"
	}
	return title
}

func tracedSpanHref(id string, h api.TracedCall) string {
	return "/runs/" + id + "/signals/trace?" + url.Values{"trace": {h.Trace}, "span": {orElse(h.Span, h.Served)}}.Encode()
}

func tracedNaming(n calls.Naming) string {
	if n == calls.NamedNone {
		return tracedUnnamed
	}
	return string(n)
}

func (st *state) twinHref(screen, scope, flow, step string) string {
	q := url.Values{}
	switch {
	case scope == api.WireScopeOutside:
		q.Set("scope", scope)
	case scope == api.WireScopeFlow:
		q.Set("flow", flow)
		q.Set("scope", scope)
	case flow != "" && step != "":
		q.Set("flow", flow)
		q.Set("step", step)
	}
	if view := st.query.Get("view"); view != "" {
		q.Set("view", view)
	}
	if len(q) == 0 {
		return "/runs/" + st.run.ID + "/" + screen
	}
	return "/runs/" + st.run.ID + "/" + screen + "?" + q.Encode()
}

func (st *state) wireTwin(v api.WireView) string {
	if v.Take != wire.SuiteTake {
		return st.twinHref("calls", api.WireScopeOutside, "", "")
	}
	return st.twinHref("calls", v.Scope, v.Flow, v.Step)
}

func (st *state) tracedTwin(v api.CallsView) string {
	if isPending(*st.run) {
		return st.twinHref("wire", st.query.Get("scope"), st.query.Get("flow"), st.query.Get("step"))
	}
	return st.twinHref("wire", v.Scope, v.Flow, v.Step)
}
