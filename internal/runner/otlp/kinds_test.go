package otlp

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/contract"
	tracev1 "go.opentelemetry.io/proto/otlp/trace/v1"
)

func TestEverySpanKindTheProtocolNamesIsStoredInLowerCaseAndUnspecifiedIsLeftOut(t *testing.T) {
	r := newReceiver(t)
	var spans []*tracev1.Span
	want := map[string]contract.SpanKind{}
	for number, name := range tracev1.Span_SpanKind_name {
		id := fmt.Sprintf("%016x", number+1)
		spans = append(spans, &tracev1.Span{TraceId: bytesOf(t, traceHex), SpanId: bytesOf(t, id), Name: name, Kind: tracev1.Span_SpanKind(number)})
		want[name] = contract.SpanKind(strings.ToLower(strings.TrimPrefix(name, "SPAN_KIND_")))
	}
	want["SPAN_KIND_UNSPECIFIED"] = ""
	if got := r.postProto(t, "/v1/traces", traces("toy-api", spans...)); got.status != 200 {
		t.Fatalf("status %d", got.status)
	}
	lines := r.lines(t)
	if len(lines) != 6 || len(want) != 6 {
		t.Fatalf("%d lines for %d protocol kinds, want 6", len(lines), len(want))
	}
	stored := map[contract.SpanKind]bool{}
	for _, l := range lines {
		if got := l.Signal.Span.Kind; got != want[l.Signal.Span.Name] {
			t.Errorf("%s stored as %q, want %q", l.Signal.Span.Name, got, want[l.Signal.Span.Name])
		}
		if l.Signal.Span.Kind != "" {
			stored[l.Signal.Span.Kind] = true
		}
	}
	contractKinds := []contract.SpanKind{contract.SpanKindInternal, contract.SpanKindServer, contract.SpanKindClient, contract.SpanKindProducer, contract.SpanKindConsumer}
	if got := slices.Sorted(maps.Keys(stored)); !slices.Equal(got, slices.Sorted(slices.Values(contractKinds))) {
		t.Fatalf("stored kinds %v, the contract names %v", got, contractKinds)
	}
}

func TestAJSONExportKeepsTheKindOfAClientAndAServerSpanWrittenAsANumberOrAName(t *testing.T) {
	r := newReceiver(t)
	body := fmt.Sprintf(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"orders"}}]},
		"scopeSpans":[{"spans":[
			{"traceId":%q,"spanId":%q,"name":"POST /pay","kind":2,"startTimeUnixNano":"1794457309000000000"},
			{"traceId":%q,"spanId":%q,"parentSpanId":%q,"name":"POST","kind":"SPAN_KIND_CLIENT","startTimeUnixNano":"1794457309100000000"},
			{"traceId":%q,"spanId":%q,"parentSpanId":%q,"name":"verify","startTimeUnixNano":"1794457309200000000"}]}]}]}`,
		traceHex, rootHex, traceHex, childHex, rootHex, traceHex, linkedHex, childHex)
	if got := r.post(t, "/v1/traces", []byte(body), "Content-Type", contentJSON); got.status != 200 {
		t.Fatalf("status %d", got.status)
	}
	kinds := map[string]contract.SpanKind{}
	for _, l := range r.lines(t) {
		kinds[l.Signal.Span.Name] = l.Signal.Span.Kind
	}
	want := map[string]contract.SpanKind{"POST /pay": contract.SpanKindServer, "POST": contract.SpanKindClient, "verify": ""}
	if !maps.Equal(kinds, want) {
		t.Fatalf("kinds %v, want %v", kinds, want)
	}
	if out := r.out.String(); strings.Count(out, `"kind":"span"`) != 3 || strings.Count(out, `"kind":`) != 5 {
		t.Fatalf("want three signal kinds and two span kinds, the unspecified one left out: %s", out)
	}
}
