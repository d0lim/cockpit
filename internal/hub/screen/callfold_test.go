package screen

import (
	"fmt"
	"strings"
	"testing"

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
