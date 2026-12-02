package calls

import (
	"cmp"
	"slices"
	"time"

	"github.com/d0lim/cockpit/internal/contract"
)

type Step struct {
	Flow   string
	Step   string
	Status contract.StepStatus
	Start  time.Time
	End    time.Time
	Calls  []int
}

type ExecStep struct {
	Name string
	Flow string
	Step string
}

type window struct {
	span *span
	exec string
	step int
}

type windows struct {
	all    []window
	byStep map[key]int
}

func (g *graph) windows() (windows, []Step) {
	w := windows{byStep: map[key]int{}}
	for _, s := range g.spans {
		if s.role == roleStep && g.runnerStarted(s.trace) {
			w.all = append(w.all, window{span: s, exec: g.execOf(s.trace), step: NoStep})
		}
	}
	slices.SortFunc(w.all, func(a, b window) int {
		return cmp.Or(a.span.start.Compare(b.span.start), cmp.Compare(a.span.trace, b.span.trace), cmp.Compare(a.span.id, b.span.id))
	})
	var steps []Step
	for i := range w.all {
		s := w.all[i].span
		w.byStep[s.key] = i
		if s.trace == g.run {
			w.all[i].step = len(steps)
			steps = append(steps, Step{Flow: s.flow, Step: s.step, Status: s.result, Start: s.start, End: s.end})
		}
	}
	return w, steps
}

func (w windows) at(t time.Time, trace string, own bool) (int, bool) {
	for i := len(w.all) - 1; i >= 0; i-- {
		s := w.all[i].span
		if own && s.trace != trace {
			continue
		}
		if s.start.After(t) {
			continue
		}
		if s.end.IsZero() || !t.Truncate(time.Millisecond).After(s.end) {
			return i, true
		}
	}
	return NoStep, false
}

func (w windows) of(call *span) (int, bool) {
	at, ok := w.byStep[key{call.trace, call.parent}]
	return at, ok
}
