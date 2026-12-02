package api

import (
	"slices"

	"github.com/d0lim/cockpit/internal/mask"
)

type selection struct{ flow, step, scope string }

type rowStep struct {
	flow, step string
	failed     bool
	rows       []int
}

type rowPick struct {
	scope, flow, step string
	rows              []int
}

func pickRows(q selection, steps []rowStep, outside []int, order func(a, b int) int, noun string) (rowPick, error) {
	switch {
	case q.scope != "" && q.scope != WireScopeOutside && q.scope != WireScopeFlow:
		return rowPick{}, badRequest("scope is outside, flow or empty")
	case q.scope == WireScopeOutside && (q.flow != "" || q.step != ""):
		return rowPick{}, badRequest("scope=outside takes no flow or step")
	case q.scope == WireScopeFlow && (q.flow == "" || q.step != ""):
		return rowPick{}, badRequest("scope=flow takes a flow and no step")
	case q.scope == WireScopeFlow:
		return pickFlow(q.flow, steps, order, noun)
	case (q.flow == "") != (q.step == ""):
		return rowPick{}, badRequest("flow and step come together")
	case q.scope == WireScopeOutside:
		return rowPick{scope: WireScopeOutside, rows: outside}, nil
	}
	at := -1
	if q.flow != "" {
		at = slices.IndexFunc(steps, func(s rowStep) bool { return s.flow == q.flow && s.step == q.step })
		if at < 0 {
			return rowPick{}, notFound("this " + noun + " has no such step")
		}
	} else if at = slices.IndexFunc(steps, func(s rowStep) bool { return s.failed }); at < 0 {
		at = slices.IndexFunc(steps, func(s rowStep) bool { return len(s.rows) > 0 })
	}
	if at < 0 {
		pick := rowPick{rows: outside}
		if len(outside) > 0 {
			pick.scope = WireScopeOutside
		}
		return pick, nil
	}
	return rowPick{scope: WireScopeStep, flow: steps[at].flow, step: steps[at].step, rows: steps[at].rows}, nil
}

func pickFlow(flow string, steps []rowStep, order func(a, b int) int, noun string) (rowPick, error) {
	var rows []int
	found := false
	for _, s := range steps {
		if s.flow == flow {
			found = true
			rows = append(rows, s.rows...)
		}
	}
	if !found {
		return rowPick{}, notFound("this " + noun + " has no such flow")
	}
	slices.SortStableFunc(rows, order)
	return rowPick{scope: WireScopeFlow, flow: flow, rows: rows}, nil
}

type textMask struct {
	m    *mask.Masker
	seen map[string]string
}

func newTextMask(m *mask.Masker) textMask { return textMask{m: m, seen: map[string]string{}} }

func (t *textMask) text(s string) string {
	if out, ok := t.seen[s]; ok {
		return out
	}
	out := t.m.Mask(s)
	t.seen[s] = out
	return out
}
