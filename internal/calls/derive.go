package calls

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/d0lim/cockpit/internal/contract"
)

type Call struct {
	Seq      int64
	Rule     Rule
	Caller   string
	Target   string
	Named    Naming
	Address  string
	Method   string
	Path     string
	Status   int
	Outcome  contract.SpanStatus
	Started  time.Time
	Finished time.Time
	Link     LinkKind
	Parent   int64
	Root     string
	Step     int
	Exec     ExecStep
	Depth    int
	Tied     bool
	Trace    string
	Span     string
	Served   string
	Carried  string
}

type Target struct {
	Name     string
	Calls    int
	Untraced bool
}

type Record struct {
	Calls    []Call
	Steps    []Step
	Outside  []int
	Targets  []Target
	Tied     bool
	Spans    int
	Kindless int
}

func Derive(t *Table, run string) Record {
	g := newGraph(t, run)
	edges := g.edges()
	drafts := make([]Call, len(edges))
	for i, e := range edges {
		drafts[i] = e.call()
	}
	name(drafts, edges)
	order := make([]int, len(edges))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		x, y := drafts[a], drafts[b]
		return cmp.Or(x.Started.Compare(y.Started), cmp.Compare(x.Trace, y.Trace), cmp.Compare(x.Span, y.Span), cmp.Compare(x.Served, y.Served))
	})
	rec := Record{Calls: make([]Call, len(edges))}
	sorted := make([]edge, len(edges))
	for at, i := range order {
		rec.Calls[at], sorted[at] = drafts[i], edges[i]
		rec.Calls[at].Seq = int64(at + 1)
	}
	w, steps := g.windows()
	rec.Steps, rec.Tied = steps, len(steps) > 0
	newTier(g, w, rec.Calls, sorted).tieAll()
	for i, c := range rec.Calls {
		if c.Step == NoStep {
			rec.Outside = append(rec.Outside, i)
			continue
		}
		rec.Steps[c.Step].Calls = append(rec.Steps[c.Step].Calls, i)
	}
	rec.Targets = targets(rec.Calls)
	for _, s := range t.spans {
		if s.role == roleService {
			rec.Spans++
			if s.kind == "" {
				rec.Kindless++
			}
		}
	}
	return rec
}

func (e edge) client() *span {
	if e.caller != nil && e.caller.sends() {
		return e.caller
	}
	return nil
}

func (e edge) call() Call {
	cl, tg := e.client(), e.target
	first := cl
	if first == nil {
		first = tg
	}
	c := Call{Rule: e.rule, Started: first.start, Finished: first.end, Outcome: first.status, Step: NoStep}
	var client, target reads
	var clientName, targetName string
	if cl != nil {
		client, clientName, c.Address, c.Carried = cl.reads, cl.name, cl.reads.address, cl.carried
	}
	if tg != nil {
		target, targetName, c.Target, c.Served, c.Trace = tg.reads, tg.name, tg.service, tg.id, tg.trace
	}
	c.Method = pick(client.method, target.method, client.nameMethod, target.nameMethod)
	c.Path = pick(target.path, client.path, target.namePath, client.namePath)
	if c.Method == "" && c.Path == "" {
		c.Path = cut(nameWithoutQueries(pick(targetName, clientName)))
	}
	c.Status = cmp.Or(client.status, target.status)
	switch {
	case e.rule == RuleRunnerUnheld:
		c.Caller = RunnerCaller
	case e.caller != nil:
		c.Caller, c.Span, c.Trace = e.caller.service, e.caller.id, e.caller.trace
	}
	return c
}

func pick(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func name(drafts []Call, edges []edge) {
	taught := map[string]map[string]bool{}
	for i, c := range drafts {
		addr := strings.ToLower(c.Address)
		if edges[i].target == nil || addr == "" || strings.HasPrefix(addr, harnessPrefix) {
			continue
		}
		if taught[addr] == nil {
			taught[addr] = map[string]bool{}
		}
		taught[addr][c.Target] = true
	}
	for i := range drafts {
		c := &drafts[i]
		services := taught[strings.ToLower(c.Address)]
		switch {
		case edges[i].target != nil:
			c.Named = NamedServed
		case c.Address == "":
			c.Named = NamedNone
		case len(services) == 1:
			c.Named = NamedAlias
			for s := range services {
				c.Target = s
			}
		default:
			c.Named, c.Target = NamedAddressed, c.Address
		}
	}
}

func targets(calls []Call) []Target {
	var out []Target
	at := map[string]int{}
	for _, c := range calls {
		i, ok := at[c.Target]
		if !ok {
			i = len(out)
			at[c.Target] = i
			out = append(out, Target{Name: c.Target, Untraced: true})
		}
		out[i].Calls++
		if c.Named == NamedServed {
			out[i].Untraced = false
		}
	}
	return out
}
