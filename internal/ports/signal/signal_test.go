package signalport

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/engine"
	"github.com/d0lim/cockpit/internal/mask"
	"github.com/d0lim/cockpit/internal/ports/porttest"
	"github.com/d0lim/cockpit/internal/signal"
)

var signalMutations = []porttest.Mutation{
	{"signals land in the run store under the port's collector", "take the collector from the script input", "red: the stored collector is the one the script named", "TestMetricEventAndSpanAreStoredUnderThePortsCollector"},
	{"the runner time source is reserved", "drop the runner tsSource check", "red: a script span with runner time is stored", "TestRunnerTimeSourceIsDeniedAndHostOrContainerTimePasses"},
	{"oversized signals are refused", "drop the MaxBytes check", "red: a 100 KiB event is stored", "TestSignalOverTheSizeLimitIsPortLimitAndOneWithinItIsStored"},
	{"refusals pass the masker", "build the refusal without mask", "red: the planted value shows in the error", "TestRefusalMessagesPassTheMasker"},
	{"the port carries a metric's unit, type and histogram", "build MetricBody from the name and the value only", "red: the stored metric has no histogram", "TestACollectorHistogramIsStoredWithItsCountAndSum"},
	{"metric-only fields do not constrain events and spans", "move unit, type and histogram back into the shared input struct", "red: an event whose type is a number is PORT_BAD_ARGS", "TestAnEventOrSpanCarryingTypeOrHistogramKeysIsStoredAsBefore"},
	{"collector metric fields that do not form a valid set fall back to the name and value", "refuse the metric when its unit, type and histogram do not decode or validate", "red: a Prometheus-style counter type is PORT_BAD_ARGS", "TestCollectorMetricFieldsThatDoNotFormAValidSetAreDroppedAndTheNameAndValueAreStored"},
	{"bodies are checked per kind", "skip the metric and span field checks", "red: a metric without a value is stored", "TestIncompleteBodiesAndUnknownMethodsAreBadArgs"},
	{"the port carries a span's kind", "build SpanBody without Kind", "red: the stored span has no kind", "TestACollectorSpanKeepsItsKindAndAnUnknownOrMistypedKindIsBadArgs"},
	{"span-only fields do not constrain metrics and events", "decode kind in the shared input struct", "red: an event whose kind is a number is PORT_BAD_ARGS", "TestACollectorSpanKeepsItsKindAndAnUnknownOrMistypedKindIsBadArgs"},
}

const planted = "PLANTED-cred-7f3a9c"

func stream(t *testing.T) *signal.Stream {
	t.Helper()
	m, err := mask.New(mask.Options{Mode: mask.Hub, Known: []string{planted}})
	if err != nil {
		t.Fatal(err)
	}
	s, err := signal.Open(filepath.Join(t.TempDir(), "run"), signal.Options{Masker: func() *mask.Masker { return m }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func raw(v string) []json.RawMessage { return []json.RawMessage{json.RawMessage(v)} }

func codeOf(err error) engine.PortCode {
	var pe *engine.PortError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func read(t *testing.T, s *signal.Stream) []contract.Signal {
	t.Helper()
	resp, err := s.Read(signal.ReadRequest{})
	if err != nil {
		t.Fatal(err)
	}
	return resp.Signals
}

func TestMetricEventAndSpanAreStoredUnderThePortsCollector(t *testing.T) {
	s := stream(t)
	p := &Port{Collector: "toy-db", Store: s}
	calls := map[string]string{
		"metric": `{"name":"rows","value":3,"attrs":{"table":"orders"},"collector":"evil"}`,
		"event":  `{"body":"order paid","id":"order-7","rev":2}`,
		"span":   `{"traceId":"t1","name":"sync","start":"2026-10-12T07:00:00Z","status":"ok"}`,
	}
	for _, method := range []string{"metric", "event", "span"} {
		if _, err := p.Call(context.Background(), method, raw(calls[method])); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
	}
	got := read(t, s)
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	for _, sig := range got {
		if sig.Collector != "toy-db" || sig.TSSource != contract.TimeSourceHost {
			t.Fatalf("%+v", sig)
		}
	}
	if got[0].Metric.Value != 3 || got[1].Event.Body != "order paid" || got[1].Rev != 2 || got[2].Span.TraceID != "t1" {
		t.Fatalf("%+v", got)
	}
}

func TestACollectorHistogramIsStoredWithItsCountAndSum(t *testing.T) {
	s := stream(t)
	p := &Port{Collector: "toy-db", Store: s}
	histogram := `{"name":"latency","value":0.6,"unit":"s","type":"histogram","id":"latency","rev":1,"histogram":{"count":3,"sum":0.6,"bounds":[0.1,0.5],"counts":[1,1,1]}}`
	if _, err := p.Call(context.Background(), "metric", raw(histogram)); err != nil {
		t.Fatal(err)
	}
	got := read(t, s)
	if len(got) != 1 || got[0].Metric == nil {
		t.Fatalf("%+v", got)
	}
	m := got[0].Metric
	if m.Unit != "s" || m.Type != contract.MetricTypeHistogram || m.Histogram == nil || m.Histogram.Count != 3 || m.Histogram.Sum != 0.6 ||
		len(m.Histogram.Bounds) != 2 || len(m.Histogram.Counts) != 3 || got[0].ID != "latency" {
		t.Fatalf("stored %+v %+v", m, m.Histogram)
	}
}

func TestCollectorMetricFieldsThatDoNotFormAValidSetAreDroppedAndTheNameAndValueAreStored(t *testing.T) {
	cases := []struct {
		in    string
		name  string
		value float64
	}{
		{`{"name":"http_requests_total","value":3,"type":"counter"}`, "http_requests_total", 3},
		{`{"name":"up","value":1,"type":"untyped"}`, "up", 1},
		{`{"name":"latency","value":5,"unit":5}`, "latency", 5},
		{`{"name":"latency","value":5,"type":"histogram"}`, "latency", 5},
	}
	ran := 0
	for _, c := range cases {
		s := stream(t)
		p := &Port{Collector: "toy-db", Store: s}
		if _, err := p.Call(context.Background(), "metric", raw(c.in)); err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		got := read(t, s)
		if len(got) != 1 || got[0].Metric == nil {
			t.Fatalf("%s: stored %+v", c.in, got)
		}
		m := got[0].Metric
		if m.Name != c.name || m.Value != c.value || m.Type != "" || m.Unit != "" || m.Histogram != nil {
			t.Fatalf("%s: stored %+v", c.in, m)
		}
		ran++
	}
	if ran != 4 {
		t.Fatalf("ran %d cases", ran)
	}
	s := stream(t)
	p := &Port{Collector: "toy-db", Store: s}
	valid := `{"name":"latency","value":0.6,"unit":"s","type":"histogram","histogram":{"count":3,"sum":0.6,"bounds":[0.1,0.5],"counts":[1,1,1]}}`
	if _, err := p.Call(context.Background(), "metric", raw(valid)); err != nil {
		t.Fatal(err)
	}
	got := read(t, s)
	if len(got) != 1 || got[0].Metric == nil || got[0].Metric.Histogram == nil || got[0].Metric.Histogram.Count != 3 || got[0].Metric.Histogram.Sum != 0.6 || got[0].Metric.Unit != "s" {
		t.Fatalf("canary: a valid histogram lost its body: %+v", got)
	}
}

func TestAnEventOrSpanCarryingTypeOrHistogramKeysIsStoredAsBefore(t *testing.T) {
	s := stream(t)
	p := &Port{Collector: "toy-db", Store: s}
	calls := map[string]string{
		"event": `{"body":"row","type":3,"histogram":"wide","unit":7}`,
		"span":  `{"traceId":"t1","name":"sync","start":"2026-10-12T07:00:00Z","status":"ok","type":["a"]}`,
	}
	for method, in := range calls {
		if _, err := p.Call(context.Background(), method, raw(in)); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
	}
	if _, err := p.Call(context.Background(), "metric", raw(`{"name":"rows","value":1,"type":"gauge"}`)); err != nil {
		t.Fatalf("canary: %v", err)
	}
	if got := read(t, s); len(got) != 3 || got[2].Metric == nil || got[2].Metric.Type != contract.MetricTypeGauge {
		t.Fatalf("canary: the metric port did not read the type: %+v", got)
	}
}

func TestRunnerTimeSourceIsDeniedAndHostOrContainerTimePasses(t *testing.T) {
	s := stream(t)
	p := &Port{Collector: "toy-db", Store: s}
	_, err := p.Call(context.Background(), "span", raw(`{"traceId":"run-1","name":"run","start":"2026-10-12T07:00:00Z","status":"ok","tsSource":"runner"}`))
	if codeOf(err) != engine.PortDenied || !strings.Contains(err.Error(), "reserved for spans the hub builds") {
		t.Fatalf("%v", err)
	}
	if _, err := p.Call(context.Background(), "event", raw(`{"body":"tail","tsSource":"container"}`)); err != nil {
		t.Fatalf("canary: %v", err)
	}
	if got := read(t, s); len(got) != 1 || got[0].TSSource != contract.TimeSourceContainer {
		t.Fatalf("%+v", got)
	}
}

func TestSignalOverTheSizeLimitIsPortLimitAndOneWithinItIsStored(t *testing.T) {
	s := stream(t)
	p := &Port{Collector: "toy-db", Store: s, MaxBytes: 1024}
	big, _ := json.Marshal(map[string]string{"body": strings.Repeat("x", 100<<10)})
	if _, err := p.Call(context.Background(), "event", []json.RawMessage{big}); codeOf(err) != engine.PortLimit {
		t.Fatalf("%v", err)
	}
	fits, _ := json.Marshal(map[string]string{"body": strings.Repeat("y", 1000)})
	if _, err := p.Call(context.Background(), "event", []json.RawMessage{fits}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, s); len(got) != 1 || len(got[0].Event.Body) != 1000 {
		t.Fatalf("%d", len(got))
	}
}

func TestRefusalMessagesPassTheMasker(t *testing.T) {
	p := &Port{Collector: "toy-db", Store: stream(t), Mask: func(s string) string { return strings.ReplaceAll(s, planted, "****") }}
	_, err := p.Call(context.Background(), "event", raw(`{"body":"x","tsSource":"`+planted+`"}`))
	if err == nil || strings.Contains(err.Error(), planted) || !strings.Contains(err.Error(), "****") {
		t.Fatalf("%v", err)
	}
}

func TestIncompleteBodiesAndUnknownMethodsAreBadArgs(t *testing.T) {
	s := stream(t)
	p := &Port{Collector: "toy-db", Store: s}
	cases := []struct{ method, arg string }{
		{"metric", `{"name":"rows"}`},
		{"metric", `{"value":1}`},
		{"span", `{"name":"x","start":"2026-10-12T07:00:00Z","status":"ok"}`},
		{"span", `{"traceId":"t","name":"x","start":"2026-10-12T07:00:00Z","status":"done"}`},
		{"trace", `{}`},
		{"event", `"not an object"`},
	}
	for _, c := range cases {
		if _, err := p.Call(context.Background(), c.method, raw(c.arg)); codeOf(err) != engine.PortBadArgs {
			t.Errorf("%s %s: %v", c.method, c.arg, err)
		}
	}
	if got := read(t, s); len(got) != 0 {
		t.Fatalf("stored %d", len(got))
	}
	if _, err := p.Call(context.Background(), "metric", raw(`{"name":"rows","value":0}`)); err != nil {
		t.Fatalf("canary: a zero metric was refused: %v", err)
	}
}

func TestACollectorSpanKeepsItsKindAndAnUnknownOrMistypedKindIsBadArgs(t *testing.T) {
	s := stream(t)
	p := &Port{Collector: "toy-db", Store: s}
	refused := []string{
		`{"traceId":"t1","name":"sync","start":"2026-10-12T07:00:00Z","status":"ok","kind":"sideways"}`,
		`{"traceId":"t1","name":"sync","start":"2026-10-12T07:00:00Z","status":"ok","kind":2}`,
	}
	for _, in := range refused {
		if _, err := p.Call(context.Background(), "span", raw(in)); codeOf(err) != engine.PortBadArgs {
			t.Errorf("%s: %v", in, err)
		}
	}
	if _, err := p.Call(context.Background(), "span", raw(`{"traceId":"t1","name":"sync","start":"2026-10-12T07:00:00Z","status":"ok","kind":"client"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Call(context.Background(), "event", raw(`{"body":"row","kind":3}`)); err != nil {
		t.Fatalf("an event's kind key constrained it: %v", err)
	}
	got := read(t, s)
	if len(refused) != 2 || len(got) != 2 || got[0].Span == nil || got[0].Span.Kind != contract.SpanKindClient || got[1].Event == nil {
		t.Fatalf("refused %d, stored %+v", len(refused), got)
	}
}

func TestSignalMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "signal_test.go", signalMutations)
}
