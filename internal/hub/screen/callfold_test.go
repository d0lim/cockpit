package screen

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/d0lim/cockpit/internal/calls"
	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/hub/api"
	"github.com/d0lim/cockpit/internal/wire"
)

func TestAFoldedCallOnTheLastLaneKeepsItsWholeLabelClearOfItsRepeatCount(t *testing.T) {
	calls := []api.WireHead{wireHead(1, callRunner, "orders", "/a", 0, 100, 101, wire.LinkExact)}
	for i := range 4 {
		from := float64(10 + i*10)
		calls = append(calls, child(wireHead(int64(i+2), "ledger", "orders", fmt.Sprintf("/events/settled/%d", i), from, from+1, from+2, wire.LinkTraced), 1))
	}
	scene := callSequence(newCallModel(wireHeads(calls), false, false, nil), noLinks())
	var label, count *callText
	for i, text := range scene.Texts {
		switch {
		case strings.HasPrefix(text.Text, "GET /events"):
			label = &scene.Texts[i]
		case strings.HasPrefix(text.Text, "×"):
			count = &scene.Texts[i]
		}
	}
	if label == nil || count == nil {
		t.Fatalf("the folded call should draw a label and a repeat count, got %+v", scene.Texts)
	}
	if strings.Contains(label.Text, "…") {
		t.Fatalf("the label should not be cut: %q", label.Text)
	}
	labelEnd := label.X + float64(len([]rune(label.Tag+label.Text)))*callCharWidth
	countStart := count.X - float64(len([]rune(count.Text+count.Note)))*callCharWidth
	if labelEnd > countStart {
		t.Fatalf("the label ends at %.0f and the repeat count starts at %.0f", labelEnd, countStart)
	}
}

func TestAFailedCallStaysOutOfTheRepeatsOfCallsThatSucceededEvenWithoutAStatus(t *testing.T) {
	at := func(ms int) time.Time { return tracedT0.Add(time.Duration(ms) * time.Millisecond) }
	v := api.CallsView{Calls: []api.TracedCall{{Seq: 1, Caller: "orders", Target: "ledger", Method: "POST", Path: "/batch", Outcome: contract.SpanStatusOK, Started: at(0), Finished: at(100), Link: calls.LinkBackground}}}
	for i, outcome := range []contract.SpanStatus{contract.SpanStatusOK, contract.SpanStatusError, contract.SpanStatusOK, contract.SpanStatusOK} {
		v.Calls = append(v.Calls, api.TracedCall{Seq: int64(i + 2), Caller: "ledger", Target: "store", Path: "select entries", Outcome: outcome,
			Started: at(10 + i*10), Finished: at(15 + i*10), Link: calls.LinkTraced, Parent: 1})
	}
	m := newCallModel(tracedHeads(v), false, false, nil)
	var seqs []int64
	for _, n := range m.nodes {
		seqs = append(seqs, n.head.Seq)
	}
	if !slices.Equal(seqs, []int64{1, 2, 3}) {
		t.Fatalf("shown calls %v", seqs)
	}
	if folded, failed := m.shown[2], m.shown[3]; len(folded.fold) != 3 || folded.head.Failed || failed.fold != nil || !failed.head.Failed {
		t.Fatalf("the three that succeeded fold, the failed one stands alone: fold %d, failed %+v", len(folded.fold), failed.head)
	}
}
