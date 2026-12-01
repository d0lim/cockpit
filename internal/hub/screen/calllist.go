package screen

import (
	"strconv"

	"github.com/d0lim/cockpit/internal/hub/api"
	"github.com/d0lim/cockpit/internal/wire"
)

type callList struct {
	heads  []callHead
	flow   bool
	nested bool
	titles map[string]string
	total  int
	offset int
	limit  int
}

func (st *state) callModel(l callList) callModel {
	m := newCallModel(l.heads, st.callTiedOnly(), l.flow, st.callOpened())
	m.titles = l.titles
	return m
}

func (st *state) callScene(l callList) callScene {
	if st.callViewName() == callViewTrace {
		return callTrace(st.callModel(l), st.callLinks())
	}
	return callSequence(st.callModel(l), st.callLinks())
}

func callPageText(l callList) string {
	if l.total == 0 {
		return "No calls here."
	}
	if len(l.heads) == 0 {
		return "Past the last of " + itoa(l.total) + " calls."
	}
	return "Calls " + itoa(l.offset+1) + " to " + itoa(l.offset+len(l.heads)) + " of " + itoa(l.total)
}

func callCount(n int) string {
	if n == 1 {
		return "1 call"
	}
	return itoa(n) + " calls"
}

func callsShort(n int) string {
	if n == 0 {
		return "no calls"
	}
	return callCount(n)
}

func (st *state) callStepHref(flow, step string) string {
	return st.href(map[string][]string{"flow": {flow}, "step": {step}, "scope": nil, "offset": nil, "call": nil, "open": nil})
}

func (st *state) callOutsideHref() string {
	return st.href(map[string][]string{"scope": {api.WireScopeOutside}, "flow": nil, "step": nil, "offset": nil, "call": nil, "open": nil})
}

func (st *state) callTargetHref(target string) string {
	set := map[string][]string{"target": nil, "offset": nil, "call": nil, "open": nil}
	if target != "" {
		set["target"] = []string{target}
	}
	return st.href(set)
}

func (st *state) callPickHref(seq int64) string {
	return st.href(map[string][]string{"call": {strconv.FormatInt(seq, 10)}})
}

func (st *state) callCloseHref() string {
	return st.href(map[string][]string{"call": nil})
}

func (st *state) callOffsetHref(offset int) string {
	return st.href(map[string][]string{"offset": {itoa(max(offset, 0))}, "call": nil, "open": nil})
}

func callScrollKey(seq int64) string {
	return "call-" + strconv.FormatInt(seq, 10)
}

type callRow struct {
	head   callHead
	offset string
	band   string
}

func callTimedHeading(l callList) string {
	if l.flow {
		return "During this flow, not tied to its steps"
	}
	return "During this step, not tied to it"
}

func callBands(l callList, rows []callRow) []callRow {
	if !l.flow {
		return rows
	}
	for i := range rows {
		if i > 0 && rows[i].head.Step == rows[i-1].head.Step {
			continue
		}
		rows[i].band = "Outside any step"
		if s := rows[i].head.Step; s != "" {
			rows[i].band = callStepLabel(l.titles, s)
		}
	}
	return rows
}

func callRows(calls []callHead) (linked, timed []callRow) {
	if len(calls) == 0 {
		return nil, nil
	}
	first := calls[0].Started
	row := func(c callHead) callRow {
		ms := c.Started.Sub(first).Milliseconds()
		return callRow{head: c, offset: "+" + durationText(&ms)}
	}
	shown := map[int64]bool{}
	for _, c := range calls {
		shown[c.Seq] = c.Tied
	}
	children := map[int64][]callHead{}
	var roots []callHead
	for _, c := range calls {
		switch {
		case c.Link == wire.LinkTime || c.Link == wire.LinkBackground:
			timed = append(timed, row(c))
		case c.Parent != 0 && shown[c.Parent]:
			children[c.Parent] = append(children[c.Parent], c)
		default:
			roots = append(roots, c)
		}
	}
	var walk func(c callHead)
	walk = func(c callHead) {
		linked = append(linked, row(c))
		for _, child := range children[c.Seq] {
			walk(child)
		}
	}
	for _, c := range roots {
		walk(c)
	}
	return linked, timed
}

var callIndents = []string{"", "pl-4", "pl-8", "pl-12", "pl-16"}

func callIndent(depth int) string { return callIndents[min(depth, len(callIndents)-1)] }

func callDuration(h callHead) string {
	if h.Open {
		return durationText(nil)
	}
	return durationText(&h.DurationMs)
}

func callResult(h callHead) (Tone, string) {
	switch {
	case h.Status == 0 && h.Failed:
		return ToneWarn, h.Word
	case h.Status == 0:
		return ToneIdle, h.Word
	case h.Status >= 400:
		return ToneBad, itoa(h.Status)
	}
	return ToneOK, itoa(h.Status)
}

func callStepLead(tied bool) string {
	if tied {
		return "in"
	}
	return "during"
}
