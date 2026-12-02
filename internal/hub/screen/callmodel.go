package screen

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/d0lim/cockpit/internal/wire"
)

const (
	callViewSequence = "sequence"
	callViewTrace    = "trace"
	callViewCalls    = "calls"
	callTiesOnly     = "only"
	callFoldAt       = 3
)

var (
	callDigits    = regexp.MustCompile(`[0-9]+`)
	callRunner    = "cockpit-runner"
	callViewNames = []string{callViewSequence, callViewTrace, callViewCalls}
)

type callNode struct {
	head  callHead
	start float64
	reply float64
	end   float64
	fold  []*callNode
	kids  []*callNode
	level int
}

type callModel struct {
	nodes    []*callNode
	shown    map[int64]*callNode
	flow     bool
	titles   map[string]string
	untraced map[string]bool
}

func callStepLabel(titles map[string]string, step string) string {
	if title := titles[step]; title != "" {
		return "step " + step + " · " + title
	}
	return "step " + step
}

func callMillis(n *callNode) float64 { return n.end - n.start }

func newCallModel(calls []callHead, tiedOnly, flow bool, open map[int64]bool) callModel {
	m := callModel{shown: map[int64]*callNode{}, flow: flow, untraced: map[string]bool{}}
	if len(calls) == 0 {
		return m
	}
	base := calls[0].Started
	for _, c := range calls {
		if c.Started.Before(base) {
			base = c.Started
		}
	}
	var kept []*callNode
	bySeq := map[int64]*callNode{}
	for _, c := range calls {
		if c.Untraced {
			m.untraced[c.Target] = true
		}
		if tiedOnly && !c.Tied {
			continue
		}
		n := &callNode{head: c, start: float64(c.Started.Sub(base)) / 1e6}
		n.end = n.start + float64(c.DurationMs)
		if !c.Finished.IsZero() {
			n.end = float64(c.Finished.Sub(base)) / 1e6
		}
		n.reply = n.end
		if !c.Replied.IsZero() {
			n.reply = max(float64(c.Replied.Sub(base))/1e6, n.start)
		}
		kept, bySeq[c.Seq] = append(kept, n), n
	}
	var roots []*callNode
	for _, n := range kept {
		if parent := bySeq[n.head.Parent]; parent != nil && parent != n {
			parent.kids = append(parent.kids, n)
		} else {
			roots = append(roots, n)
		}
	}
	m.collect(roots, open)
	slices.SortStableFunc(m.nodes, func(a, b *callNode) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.head.Seq, b.head.Seq))
	})
	return m
}

func (m *callModel) collect(list []*callNode, open map[int64]bool) {
	groups := map[string][]*callNode{}
	var order []string
	for _, n := range list {
		key := callShape(n)
		if _, seen := groups[key]; !seen {
			order = append(order, key)
		}
		groups[key] = append(groups[key], n)
	}
	for _, key := range order {
		group := groups[key]
		if len(group) >= callFoldAt && !open[group[0].head.Seq] {
			group[0].fold = group
			group = group[:1]
		}
		for _, n := range group {
			m.nodes = append(m.nodes, n)
			m.shown[n.head.Seq] = n
			m.collect(n.kids, open)
		}
	}
}

func callShape(n *callNode) string {
	h := n.head
	kids := make([]string, 0, len(n.kids))
	for _, k := range n.kids {
		kids = append(kids, callShape(k))
	}
	slices.Sort(kids)
	return strings.Join([]string{h.Caller, h.Target, h.Method, callPathShape(h.Path), itoa(h.Status), strconv.FormatBool(h.Failed), string(h.Link), h.Step}, "\x00") + "[" + strings.Join(kids, ",") + "]"
}

func callPathShape(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if len(part) >= 12 && strings.ContainsAny(part, "0123456789") {
			parts[i] = "#"
		}
	}
	return callDigits.ReplaceAllString(strings.Join(parts, "/"), "#")
}

func callFoldEvery(fold []*callNode) float64 {
	gaps := make([]float64, 0, len(fold)-1)
	for i := 1; i < len(fold); i++ {
		gaps = append(gaps, fold[i].start-fold[i-1].start)
	}
	slices.Sort(gaps)
	return gaps[len(gaps)/2]
}

func (m callModel) lanes() []string {
	var out []string
	add := func(name string) {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, n := range m.nodes {
		if n.head.Caller == callRunner {
			add(callRunner)
			break
		}
	}
	for _, n := range m.nodes {
		add(n.head.Caller)
		add(n.head.Target)
	}
	return out
}

func callLaneName(name string) string {
	if name == callRunner {
		return "runner"
	}
	return name
}

func (m callModel) laneLabel(name string) string {
	if m.untraced[name] {
		return callLaneName(name) + " ·"
	}
	return callLaneName(name)
}

func callMs(ms float64) string {
	switch {
	case ms < 1:
		return strconv.FormatFloat(ms, 'f', 1, 64) + "ms"
	case ms < 1000:
		return strconv.FormatFloat(ms, 'f', 0, 64) + "ms"
	case ms < 10000:
		return strconv.FormatFloat(ms/1000, 'f', 2, 64) + "s"
	}
	return strconv.FormatFloat(ms/1000, 'f', 1, 64) + "s"
}

func callEvidence(h callHead) string {
	class := "wire-ev-" + string(h.Link)
	if h.Failed {
		class += " wire-failed"
	}
	return class
}

func callHollow(h callHead) bool {
	return h.Link == wire.LinkTime || h.Link == wire.LinkBackground || h.Link == wire.LinkNone
}

func callStatusText(h callHead) string {
	if h.Status == 0 {
		return h.Word
	}
	return itoa(h.Status)
}

func (h callHead) shortPath(room int) string {
	path := h.Path
	if path == "" {
		return h.NoPath
	}
	runes := []rune(path)
	if len(runes) <= room {
		return path
	}
	parts := strings.Split(path, "/")
	tail := ""
	for i := len(parts) - 1; i > 0; i-- {
		next := "/" + parts[i] + tail
		if len([]rune(next))+1 > room {
			break
		}
		tail = next
	}
	if tail != "" {
		return "…" + tail
	}
	return "…" + string(runes[len(runes)-max(room-1, 1):])
}

func (m callModel) foldRoom() float64 {
	for _, n := range m.shown {
		if n.fold != nil {
			return seqFold
		}
	}
	return 0
}
