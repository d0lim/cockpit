package api

import (
	"cmp"
	"slices"

	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/wire"
)

func (r *Reader) Wire(id string, q WireQuery) (WireView, error) {
	run, err := r.wireRun(id)
	if err != nil {
		return WireView{}, err
	}
	standing, err := r.wireStanding(run)
	if err != nil {
		return WireView{}, err
	}
	limit := q.Limit
	if limit <= 0 {
		limit = WirePageSize
	}
	view := WireView{
		ID: run.view.ID, WireStanding: standing, Steps: []WireStep{}, Routes: []WireRouteCalls{}, Calls: []WireHead{},
		Offset: max(q.Offset, 0), Limit: min(limit, wirePageMax),
	}
	if len(standing.Takes) == 0 {
		return view, nil
	}
	view.Take = q.Take
	if view.Take == "" {
		view.Take = defaultTake(standing.Takes)
	}
	rec, err := r.wireRecord(run, view.Take)
	if err != nil {
		return WireView{}, err
	}
	status := rec.index.Status
	view.Record, view.Outside = &status, len(rec.outside)
	view.Steps, view.Routes = wireSteps(rec, run.mask), wireRoutes(rec, run.mask)
	steps := make([]rowStep, len(view.Steps))
	for i, s := range view.Steps {
		steps[i] = rowStep{flow: s.Flow, step: s.Step, failed: s.Status == contract.StepStatusFailed, rows: rec.steps[i].heads}
	}
	heads := rec.index.Heads
	pick, err := pickRows(selection{flow: q.Flow, step: q.Step, scope: q.Scope}, steps, rec.outside, func(a, b int) int {
		return cmp.Or(heads[a].Started.Compare(heads[b].Started), cmp.Compare(heads[a].Seq, heads[b].Seq))
	}, "take")
	if err != nil {
		return WireView{}, err
	}
	view.Scope, view.Flow, view.Step = pick.scope, pick.flow, pick.step
	rows := pick.rows
	if rows, err = filterWireTarget(rec, rows, view.Routes, q.Target); err != nil {
		return WireView{}, err
	}
	view.Total = len(rows)
	start := min(view.Offset, len(rows))
	for _, i := range rows[start:min(start+view.Limit, len(rows))] {
		view.Calls = append(view.Calls, wireHead(rec, i, run.mask))
	}
	return view, nil
}

func wireSteps(rec *wireRecord, m *wireMask) []WireStep {
	out := make([]WireStep, len(rec.index.Steps))
	for i, ref := range rec.index.Steps {
		c := rec.steps[i]
		out[i] = WireStep{
			Flow: m.text(ref.Flow), Step: m.text(ref.Step), Title: m.text(rec.titles[wireStepKey{ref.Flow, ref.Step}]), Status: ref.Status,
			Exact: c.exact, Traced: c.traced, Nested: c.nested, Background: c.background, Time: c.timed,
		}
	}
	return out
}

func wireRoutes(rec *wireRecord, m *wireMask) []WireRouteCalls {
	out := make([]WireRouteCalls, len(rec.index.Routes))
	for i, route := range rec.index.Routes {
		out[i] = WireRouteCalls{Name: m.text(string(route.Name)), Service: m.text(route.Service), Port: route.Port, Calls: rec.routes[i]}
	}
	return out
}

func filterWireTarget(rec *wireRecord, rows []int, routes []WireRouteCalls, target string) ([]int, error) {
	if target == "" {
		return rows, nil
	}
	at := slices.IndexFunc(routes, func(r WireRouteCalls) bool { return r.Name == target })
	if at < 0 {
		return nil, notFound("this take has no such route")
	}
	route := rec.index.Routes[at]
	var out []int
	for _, i := range rows {
		if routeTakes(route.Service, route.Port, rec.index.Heads[i]) {
			out = append(out, i)
		}
	}
	return out, nil
}

func wireHead(rec *wireRecord, i int, m *wireMask) WireHead {
	h := rec.index.Heads[i]
	head := WireHead{
		Seq: h.Seq, Caller: m.text(h.Caller), Target: m.text(h.Target), Port: h.Port, Method: m.text(h.Method), Path: m.text(h.Path),
		Status: h.Status, Outcome: h.Outcome, Withheld: h.Withheld, Started: h.Started, Replied: h.Replied, Finished: h.Finished,
		DurationMs: h.DurationMs, Link: h.Link.Kind, Parent: h.Link.Parent, Route: h.Link.Route, Root: m.text(h.Link.Root), Depth: rec.depth[i],
	}
	if s := h.Link.Step; h.Link.Kind != wire.LinkNone && s >= 0 && s < len(rec.index.Steps) {
		head.Step = m.text(rec.index.Steps[s].Step)
	}
	return head
}
