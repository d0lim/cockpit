package screen

import (
	"html"
	"net/http"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/ports/porttest"
)

var tracedMaskMutations = []porttest.Mutation{
	{"a traced call's path and target reach the table and the panel masked", "return c.Path and c.Target without m.text from tracedHead in the API", "red: the planted path and target are in the table and the panel", "TestTheCallsScreenShowsATracedCallsPathAndTargetOnlyMasked"},
	{"the diagrams and the Mermaid text of traced calls reach the screen masked", "return c.Path and c.Target without m.text from tracedHead in the API", "red: the planted path is in the SVG and in data-copy", "TestTheTracedDiagramsAndTheMermaidTextHoldOnlyMaskedNames"},
}

func TestTracedMaskMutationRecordNamesEveryTestInThisFile(t *testing.T) {
	porttest.AssertMutationRecord(t, "calls_test.go", tracedMaskMutations)
}

func TestTheCallsScreenShowsATracedCallsPathAndTargetOnlyMasked(t *testing.T) {
	f := newFixture(t)
	base := tracedRun(t, f) + "/calls"
	status, _, body := f.get(base + "?flow=alpha&step=a2&view=calls&call=3")
	if status != http.StatusOK || strings.Contains(body, planted) || !strings.Contains(body, "****") {
		t.Fatalf("%d planted %v masked %v", status, strings.Contains(body, planted), strings.Contains(body, "****"))
	}
	region, panel := section(t, body, "calls"), section(t, body, tracedPanelID)
	for _, want := range []string{"POST /charge/" + maskedPlanted, "cockpit-runner → psp-" + maskedPlanted, ">psp-" + maskedPlanted + " ·<"} {
		if !strings.Contains(region, want) {
			t.Errorf("canary: the region lacks %q", want)
		}
	}
	for _, want := range []string{"cockpit-runner → psp-" + maskedPlanted, "/charge/" + maskedPlanted} {
		if !strings.Contains(panel, want) {
			t.Errorf("canary: the panel lacks %q", want)
		}
	}
}

func TestTheTracedDiagramsAndTheMermaidTextHoldOnlyMaskedNames(t *testing.T) {
	f := newFixture(t)
	base := tracedRun(t, f) + "/calls"
	views := []string{callViewSequence, callViewTrace}
	for _, view := range views {
		_, _, body := f.get(base + "?flow=alpha&scope=flow&view=" + view)
		region := html.UnescapeString(section(t, body, "calls"))
		if strings.Contains(region, planted) || !strings.Contains(region, "<svg") || !strings.Contains(region, "/charge/"+maskedPlanted) {
			t.Fatalf("%s: planted %v, masked path drawn %v", view, strings.Contains(region, planted), strings.Contains(region, "/charge/"+maskedPlanted))
		}
		if !strings.Contains(region, "POST /charge/"+maskedPlanted+"\n") || !strings.Contains(region, " as psp-"+maskedPlanted+" ·\n") {
			t.Fatalf("%s: the Mermaid text lacks the masked path or the untraced lane", view)
		}
	}
	if len(views) != 2 {
		t.Fatal("view count")
	}
}
