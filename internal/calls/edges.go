package calls

import "github.com/d0lim/cockpit/internal/contract"

type edge struct {
	rule   Rule
	caller *span
	target *span
}

type targetRule struct {
	rule  Rule
	match func(g *graph, t, p *span, held bool) ([]*span, bool)
}

var noCallerSide = []*span{nil}

var targetRules = []targetRule{
	{RuleRunnerCall, func(_ *graph, _, p *span, held bool) ([]*span, bool) {
		return []*span{p}, held && p.role == roleCall
	}},
	{RuleOtherService, func(_ *graph, t, p *span, held bool) ([]*span, bool) {
		return []*span{p}, held && p.role == roleService && p.service != t.service
	}},
	{RuleOwnClient, func(_ *graph, t, p *span, held bool) ([]*span, bool) {
		return []*span{p}, t.serves() && held && p.role == roleService && p.service == t.service && p.sends()
	}},
	{RuleLink, func(g *graph, t, _ *span, _ bool) ([]*span, bool) {
		if t.kind != contract.SpanKindConsumer {
			return nil, false
		}
		var producers []*span
		for _, l := range g.linked(t) {
			if l.role == roleService && l.kind == contract.SpanKindProducer {
				producers = append(producers, l)
			}
		}
		return producers, len(producers) > 0
	}},
	{RuleRunnerUnheld, func(g *graph, t, _ *span, held bool) ([]*span, bool) {
		return noCallerSide, t.serves() && g.runnerStarted(t.trace) && t.parent != "" && !held
	}},
	{RuleUnknownCaller, func(_ *graph, t, _ *span, held bool) ([]*span, bool) {
		return noCallerSide, t.serves() && !held
	}},
}

func (g *graph) edges() []edge {
	var out []edge
	sides := map[*span]bool{}
	for _, t := range g.spans {
		if t.role != roleService {
			continue
		}
		p, held := g.parentOf(t)
		for _, r := range targetRules {
			callers, ok := r.match(g, t, p, held)
			if !ok {
				continue
			}
			for _, c := range callers {
				out = append(out, edge{rule: r.rule, caller: c, target: t})
				if c != nil {
					sides[c] = true
				}
			}
			break
		}
	}
	below := map[*span]bool{}
	for _, s := range g.spans {
		if !s.sends() || sides[s] || g.busyBelow(s, sides, below, map[*span]bool{}) {
			continue
		}
		rule := RuleClientLeaf
		if s.role == roleCall {
			rule = RuleRunnerLeaf
		}
		out = append(out, edge{rule: rule, caller: s})
	}
	return out
}

func (g *graph) busyBelow(s *span, sides, memo, walking map[*span]bool) bool {
	if busy, ok := memo[s]; ok {
		return busy
	}
	if walking[s] {
		return false
	}
	walking[s] = true
	busy := false
	for _, c := range g.children[s.key] {
		if c.service != s.service || c.role != s.role {
			continue
		}
		if sides[c] || c.sends() || g.busyBelow(c, sides, memo, walking) {
			busy = true
			break
		}
	}
	memo[s] = busy
	return busy
}
