package calls

import (
	"strconv"
	"testing"
	"time"

	"github.com/d0lim/cockpit/internal/contract"
)

const run = "run-20261019-010011-abc1234"

var base = time.Date(2026, 10, 19, 1, 0, 0, 0, time.UTC)

func at(ms int) string {
	return base.Add(time.Duration(ms) * time.Millisecond).Format(time.RFC3339Nano)
}

type sp struct {
	trace, id, parent, service, name string
	kind                             contract.SpanKind
	start, end                       int
	attrs                            contract.Attrs
	links                            []contract.SpanLink
	rev                              int
}

func (s sp) signal() contract.Signal {
	attrs := contract.Attrs{"service": s.service}
	for k, v := range s.attrs {
		attrs[k] = v
	}
	trace := s.trace
	if trace == "" {
		trace = run
	}
	name := s.name
	if name == "" {
		name = s.id
	}
	return contract.Signal{
		Kind: contract.SignalKindSpan, Collector: "otlp", ID: s.id, Rev: s.rev, Attrs: attrs,
		Span: &contract.SpanBody{TraceID: trace, ParentID: s.parent, Name: name, Start: at(s.start), End: at(s.end), Status: contract.SpanStatusOK, Links: s.links, Kind: s.kind},
	}
}

func step(trace, flow, id string, start, end int) contract.Signal {
	if trace == "" {
		trace = run
	}
	return contract.Signal{
		Kind: contract.SignalKindSpan, Collector: "runner", ID: "step:" + flow + "/" + id, Attrs: contract.Attrs{"flow": flow, "step": id, "status": "passed"},
		Span: &contract.SpanBody{TraceID: trace, ParentID: "flow:" + flow, Name: id, Start: at(start), End: at(end), Status: contract.SpanStatusOK},
	}
}

func runnerCall(trace, flow, id string, n, start int, host, carried string) contract.Signal {
	if trace == "" {
		trace = run
	}
	attrs := contract.Attrs{"method": "post", "host": host, "path": "/orders?debug=1", "status": float64(201)}
	if carried != "" {
		attrs["spanId"] = carried
	}
	return contract.Signal{
		Kind: contract.SignalKindSpan, Collector: "runner", ID: "call:" + flow + "/" + id + "/" + strconv.Itoa(n), Attrs: attrs,
		Span: &contract.SpanBody{TraceID: trace, ParentID: "step:" + flow + "/" + id, Name: "POST /orders", Start: at(start), End: at(start + 5), Status: contract.SpanStatusOK},
	}
}

func derive(sigs ...contract.Signal) Record {
	t := NewTable(0)
	for i, s := range sigs {
		s.Seq = int64(i + 1)
		t.Add(s)
	}
	return Derive(t, run)
}

func only(t *testing.T, rec Record) Call {
	t.Helper()
	if len(rec.Calls) != 1 {
		t.Fatalf("want one call, got %d: %+v", len(rec.Calls), rec.Calls)
	}
	return rec.Calls[0]
}

func bySpans(t *testing.T, rec Record, span, served string) Call {
	t.Helper()
	for _, c := range rec.Calls {
		if c.Span == span && c.Served == served {
			return c
		}
	}
	t.Fatalf("no call from %q to %q in %+v", span, served, rec.Calls)
	return Call{}
}
