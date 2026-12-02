package screen

import (
	"time"

	"github.com/d0lim/cockpit/internal/hub/api"
	"github.com/d0lim/cockpit/internal/wire"
)

const wireNoPath = "(path not kept)"

type callHead struct {
	Seq            int64
	Caller, Target string
	Method, Path   string
	NoPath         string
	Status         int
	Word, Note     string
	Failed, Open   bool
	Tied, Untraced bool
	Started        time.Time
	Replied        time.Time
	Finished       time.Time
	DurationMs     int64
	Link           wire.LinkKind
	Parent         int64
	Root, Step     string
	Depth          int
}

func (h callHead) pathText() string { return orElse(h.Path, h.NoPath) }

func headOfWire(h api.WireHead) callHead {
	out := callHead{
		Seq: h.Seq, Caller: h.Caller, Target: h.Target, Method: h.Method, Path: h.Path, NoPath: wireNoPath,
		Status: h.Status, Word: wireOutcomes[h.Outcome], Failed: h.Status == 0 || h.Status >= 400,
		Open: h.Outcome == wire.OutcomeIncomplete && h.DurationMs == 0, Tied: api.WireLinkTied(h.Link),
		Started: h.Started, Replied: h.Replied, Finished: h.Finished, DurationMs: h.DurationMs,
		Link: h.Link, Parent: h.Parent, Root: h.Root, Step: h.Step, Depth: h.Depth,
	}
	if h.Status != 0 && h.Outcome != wire.OutcomeAnswered {
		out.Note = wireOutcomes[h.Outcome]
	}
	return out
}

func wireHeads(heads []api.WireHead) []callHead {
	out := make([]callHead, len(heads))
	for i, h := range heads {
		out[i] = headOfWire(h)
	}
	return out
}
