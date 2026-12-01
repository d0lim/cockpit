package screen

import (
	"strconv"
	"strings"

	"github.com/d0lim/cockpit/internal/hub/api"
)

var callMermaidText = strings.NewReplacer("#", "#35;", ";", "#59;", "%", "#37;", "\r", " ", "\n", " ")

func callMermaid(m callModel) string {
	var b strings.Builder
	b.WriteString("sequenceDiagram\n")
	lanes := m.lanes()
	alias := make(map[string]string, len(lanes))
	for i, name := range lanes {
		alias[name] = "p" + strconv.Itoa(i)
		b.WriteString("    participant " + alias[name] + " as " + callMermaidText.Replace(callLaneName(name)) + "\n")
	}
	span := ""
	if len(lanes) > 1 {
		span = alias[lanes[0]] + "," + alias[lanes[len(lanes)-1]]
	} else if len(lanes) == 1 {
		span = alias[lanes[0]]
	}
	step := ""
	for _, e := range seqEvents(m) {
		n, h := e.node, e.node.head
		if !e.reply && m.flow && h.Step != step {
			step = h.Step
			b.WriteString("    Note over " + span + ": " + callMermaidText.Replace(callStepLabel(m.titles, step)) + "\n")
		}
		from, to := alias[h.Caller], alias[h.Target]
		if e.reply {
			b.WriteString("    " + to + callMermaidReply(h) + from + ": " + callMermaidText.Replace(callStatusText(h)+" · "+callMs(callMillis(n))) + "\n")
			continue
		}
		b.WriteString("    " + from + callMermaidArrow(h) + to + ": " + callMermaidText.Replace(callMermaidLabel(n)) + "\n")
	}
	return b.String()
}

func callMermaidArrow(h api.WireHead) string {
	if callHollow(h) {
		return "-)"
	}
	return "->>"
}

func callMermaidReply(h api.WireHead) string {
	if h.Status == 0 {
		return "--x"
	}
	return "-->>"
}

func callMermaidLabel(n *callNode) string {
	h := n.head
	label := h.Method + " " + orElse(h.Path, "(path not kept)")
	if n.fold != nil {
		label += " ×" + itoa(len(n.fold)) + " every " + callMs(callFoldEvery(n.fold))
	}
	return label
}
