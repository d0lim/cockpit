package signal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/contract"
)

func spanOfKind(n int, kind contract.SpanKind) contract.Signal {
	sig := serviceSpanUnder(fmt.Sprintf("w3c:%016x", n), runID, "")
	sig.Span.Kind = kind
	return sig
}

func TestASpanWithAKnownKindOrNoKindIsStoredAndAnUnknownKindIsRefused(t *testing.T) {
	s := openAt(t, runDir(t), DefaultCaps(), masker(t))
	unknown := []contract.SpanKind{"sideways", "SERVER", "SPAN_KIND_CLIENT"}
	for i, kind := range unknown {
		if _, err := s.Append(spanOfKind(100+i, kind)); err == nil || !strings.Contains(err.Error(), "unknown span kind") {
			t.Errorf("kind %q: %v", kind, err)
		}
	}
	known := []contract.SpanKind{"", contract.SpanKindInternal, contract.SpanKindServer, contract.SpanKindClient, contract.SpanKindProducer, contract.SpanKindConsumer}
	for i, kind := range known {
		mustAppend(t, s, spanOfKind(i+1, kind))
	}
	got := readAll(t, s, 0).Signals
	if len(unknown) != 3 || len(known) != 6 || len(got) != len(known) {
		t.Fatalf("refused %d, stored %d of %d known kinds", len(unknown), len(got), len(known))
	}
	for i, sig := range got {
		if sig.Span.Kind != known[i] {
			t.Errorf("span %s reads kind %q, want %q", sig.ID, sig.Span.Kind, known[i])
		}
	}
}
