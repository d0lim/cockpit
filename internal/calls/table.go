package calls

import (
	"strings"
	"time"

	"github.com/d0lim/cockpit/internal/contract"
)

type key struct{ trace, id string }

type role uint8

const (
	roleService role = iota
	roleStep
	roleCall
)

type span struct {
	key
	role    role
	parent  string
	service string
	name    string
	kind    contract.SpanKind
	start   time.Time
	end     time.Time
	status  contract.SpanStatus
	links   []key
	reads   reads
	flow    string
	step    string
	result  contract.StepStatus
	carried string
	rev     int
	seq     int64
}

type Table struct {
	limit  int
	spans  map[key]*span
	capped bool
}

func NewTable(limit int) *Table {
	return &Table{limit: limit, spans: map[key]*span{}}
}

func (t *Table) Capped() bool { return t.capped }

func (t *Table) Len() int { return len(t.spans) }

func (t *Table) Add(sig contract.Signal) bool {
	s, ok := parse(sig)
	if !ok {
		return false
	}
	cur, held := t.spans[s.key]
	if held && (s.rev < cur.rev || s.rev == cur.rev && s.seq <= cur.seq) {
		return false
	}
	if !held && t.limit > 0 && len(t.spans) >= t.limit {
		t.capped = true
		return false
	}
	t.spans[s.key] = s
	return true
}

func parse(sig contract.Signal) (*span, bool) {
	if sig.Kind != contract.SignalKindSpan || sig.Span == nil || sig.ID == "" || sig.Span.TraceID == "" {
		return nil, false
	}
	b := sig.Span
	s := &span{
		key: key{trace: b.TraceID, id: sig.ID}, parent: b.ParentID, name: b.Name, kind: b.Kind,
		start: instant(b.Start), end: instant(b.End), status: b.Status, rev: sig.Rev, seq: sig.Seq,
	}
	for _, l := range b.Links {
		s.links = append(s.links, key{trace: l.TraceID, id: l.SpanID})
	}
	switch {
	case sig.Collector == otlpCollector:
		s.role, s.service = roleService, text(sig.Attrs, "service")
		s.reads = readSpan(sig.Attrs, b.Kind, b.Name)
	case sig.Collector == runnerSource && strings.HasPrefix(sig.ID, stepPrefix):
		s.role, s.kind = roleStep, ""
		s.flow, s.step, s.result = text(sig.Attrs, "flow"), text(sig.Attrs, "step"), contract.StepStatus(text(sig.Attrs, "status"))
	case sig.Collector == runnerSource && strings.HasPrefix(sig.ID, callPrefix):
		s.role, s.kind, s.service = roleCall, "", RunnerCaller
		s.reads, s.carried = readRunnerCall(sig.Attrs, b.Name), text(sig.Attrs, "spanId")
	default:
		return nil, false
	}
	return s, true
}

func text(attrs contract.Attrs, name string) string {
	v, _ := attrs[name].(string)
	return v
}

func instant(ts string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return time.Time{}
	}
	return t
}
