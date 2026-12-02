package calls

type tieState uint8

const (
	pending tieState = iota
	walking
	done
)

type tier struct {
	g        *graph
	w        windows
	calls    []Call
	edges    []edge
	servedBy map[*span][]int
	state    []tieState
	window   []int
}

func newTier(g *graph, w windows, calls []Call, edges []edge) *tier {
	t := &tier{g: g, w: w, calls: calls, edges: edges, servedBy: map[*span][]int{}, state: make([]tieState, len(calls)), window: make([]int, len(calls))}
	for i, e := range edges {
		if e.target != nil {
			t.servedBy[e.target] = append(t.servedBy[e.target], i)
		}
	}
	return t
}

func (t *tier) tieAll() {
	for i := range t.calls {
		t.tie(i)
	}
}

func (t *tier) tie(i int) {
	if t.state[i] != pending {
		return
	}
	t.state[i] = walking
	c, e := &t.calls[i], t.edges[i]
	started, inside := t.w.at(c.Started, "", false)
	if !inside {
		started = NoStep
	}
	switch {
	case e.caller != nil && e.caller.role == roleCall:
		at, ok := t.w.of(e.caller)
		if !ok {
			at, _ = t.w.at(c.Started, e.caller.trace, true)
		}
		t.place(i, LinkExact, at, true)
	case e.rule == RuleRunnerUnheld:
		if at, ok := t.w.at(c.Started, e.target.trace, true); ok {
			t.place(i, LinkExact, at, true)
			break
		}
		t.walk(i, started)
	default:
		t.walk(i, started)
	}
	t.state[i] = done
}

func (t *tier) walk(i, started int) {
	e := t.edges[i]
	a := e.caller
	if a == nil {
		a = e.target
	}
	seen := map[*span]bool{a: true}
	for {
		if j, ok := t.reached(i, a); ok {
			if t.state[j] == walking {
				break
			}
			t.below(i, j, started)
			return
		}
		if a.parent == "" {
			t.calls[i].Root = cut(a.name)
			t.place(i, LinkBackground, started, false)
			return
		}
		p, held := t.g.parentOf(a)
		if !held || seen[p] {
			break
		}
		seen[p] = true
		a = p
	}
	if started == NoStep {
		t.place(i, LinkNone, NoStep, false)
		return
	}
	t.place(i, LinkTime, started, false)
}

func (t *tier) reached(i int, a *span) (int, bool) {
	for _, j := range t.servedBy[a] {
		if j != i {
			return j, true
		}
	}
	return 0, false
}

func (t *tier) below(i, j, started int) {
	t.tie(j)
	parent := t.calls[j]
	t.calls[i].Parent = parent.Seq
	if parent.Tied {
		t.place(i, LinkTraced, t.window[j], true)
		if t.window[i] == t.window[j] {
			t.calls[i].Depth = parent.Depth + 1
		}
		return
	}
	at := started
	if at == NoStep {
		at = t.window[j]
	}
	t.place(i, LinkTraced, at, false)
}

func (t *tier) place(i int, link LinkKind, at int, isTied bool) {
	c := &t.calls[i]
	c.Link, c.Tied, t.window[i] = link, isTied, at
	if at == NoStep {
		return
	}
	w := t.w.all[at]
	c.Step = w.step
	if w.exec != "" {
		c.Exec = ExecStep{Name: w.exec, Flow: w.span.flow, Step: w.span.step}
	}
}
