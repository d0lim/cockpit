package calls

import (
	"strings"

	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/tracectx"
)

type graph struct {
	run      string
	spans    map[key]*span
	carried  map[key]*span
	children map[key][]*span
	traces   map[string]string
}

func newGraph(t *Table, run string) *graph {
	g := &graph{run: run, spans: t.spans, carried: map[key]*span{}, children: map[key][]*span{}, traces: map[string]string{}}
	g.traces[w3cPrefix+tracectx.TraceID(run)] = run
	for _, s := range t.spans {
		if s.role == roleCall && s.carried != "" {
			g.carried[key{s.trace, w3cPrefix + s.carried}] = s
		}
		if exec, ok := strings.CutPrefix(s.trace, run+execInfix); ok && exec != "" {
			g.traces[w3cPrefix+tracectx.ExecTraceID(run, exec)] = s.trace
		}
	}
	for _, s := range t.spans {
		if p, held := g.parentOf(s); held && s.role == roleService {
			g.children[p.key] = append(g.children[p.key], s)
		}
	}
	return g
}

func (g *graph) parentOf(s *span) (*span, bool) {
	if s.parent == "" {
		return nil, false
	}
	k := key{s.trace, s.parent}
	if p, ok := g.spans[k]; ok {
		return p, true
	}
	if p, ok := g.carried[k]; ok {
		return p, true
	}
	return nil, false
}

func (g *graph) linked(s *span) []*span {
	var out []*span
	seen := map[key]bool{}
	for _, l := range s.links {
		if mapped, ok := g.traces[l.trace]; ok {
			l.trace = mapped
		}
		if p, ok := g.spans[l]; ok && !seen[l] {
			seen[l] = true
			out = append(out, p)
		}
	}
	return out
}

func (g *graph) runnerStarted(trace string) bool {
	return trace == g.run || strings.HasPrefix(trace, g.run+execInfix)
}

func (g *graph) execOf(trace string) string {
	name, _ := strings.CutPrefix(trace, g.run+execInfix)
	if name == trace {
		return ""
	}
	return name
}

func (s *span) serves() bool {
	return s.kind == contract.SpanKindServer || s.kind == contract.SpanKindConsumer
}

func (s *span) sends() bool {
	return s.role == roleCall || s.kind == contract.SpanKindClient || s.kind == contract.SpanKindProducer
}
