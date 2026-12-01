package api

import (
	"cmp"
	"slices"

	"github.com/d0lim/cockpit/internal/calls"
	"github.com/d0lim/cockpit/internal/contract"
)

func (r *Reader) Calls(id string, q CallsQuery) (CallsView, error) {
	id, read, m, err := r.tracedCalls(id)
	if err != nil {
		return CallsView{}, err
	}
	rec := read.rec
	limit := q.Limit
	if limit <= 0 {
		limit = WirePageSize
	}
	view := CallsView{
		ID: id, Source: read.source, Tied: rec.Tied, Spans: rec.Spans, Kindless: rec.Kindless, Dropped: read.dropped, Capped: read.capped,
		Targets: callsTargets(rec, m), Steps: make([]CallsStep, len(rec.Steps)), Outside: len(rec.Outside), Calls: []TracedCall{},
		Offset: max(q.Offset, 0), Limit: min(limit, wirePageMax),
	}
	steps := make([]rowStep, len(rec.Steps))
	for i, s := range rec.Steps {
		view.Steps[i] = callsStep(rec, s, read.titles, m)
		steps[i] = rowStep{flow: view.Steps[i].Flow, step: view.Steps[i].Step, failed: s.Status == contract.StepStatusFailed, rows: s.Calls}
	}
	pick, err := pickRows(selection{flow: q.Flow, step: q.Step, scope: q.Scope}, steps, rec.Outside, cmp.Compare[int], "run")
	if err != nil {
		return CallsView{}, err
	}
	view.Scope, view.Flow, view.Step = pick.scope, pick.flow, pick.step
	rows := pick.rows
	if q.Target != "" {
		if !slices.ContainsFunc(view.Targets, func(t CallsTarget) bool { return t.Name == q.Target }) {
			return CallsView{}, notFound("this run has no such target")
		}
		rows = slices.DeleteFunc(slices.Clone(rows), func(i int) bool { return m.text(rec.Calls[i].Target) != q.Target })
	}
	view.Total = len(rows)
	start := min(view.Offset, len(rows))
	for _, i := range rows[start:min(start+view.Limit, len(rows))] {
		view.Calls = append(view.Calls, tracedHead(rec, i, m))
	}
	return view, nil
}

func callsTargets(rec *calls.Record, m *textMask) []CallsTarget {
	out := make([]CallsTarget, len(rec.Targets))
	for i, t := range rec.Targets {
		out[i] = CallsTarget{Name: m.text(t.Name), Calls: t.Calls, Untraced: t.Untraced}
	}
	return out
}

func callsStep(rec *calls.Record, s calls.Step, titles map[wireStepKey]string, m *textMask) CallsStep {
	out := CallsStep{Flow: m.text(s.Flow), Step: m.text(s.Step), Title: m.text(titles[wireStepKey{s.Flow, s.Step}]), Status: s.Status}
	for _, i := range s.Calls {
		switch rec.Calls[i].Link {
		case calls.LinkExact:
			out.Exact++
		case calls.LinkTraced:
			out.Traced++
		case calls.LinkBackground:
			out.Background++
		case calls.LinkTime:
			out.Time++
		}
	}
	return out
}
