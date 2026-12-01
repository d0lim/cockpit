package screen

import (
	"slices"
	"strconv"

	"github.com/d0lim/cockpit/internal/hub/api"
)

const callCharWidth = 6.35

type callRect struct {
	X, Y, W, H float64
	Class      string
}

type callPath struct {
	D     string
	Class string
}

type callText struct {
	X, Y   float64
	Text   string
	Tag    string
	Note   string
	Class  string
	Anchor string
	Href   string
}

type callHit struct {
	Seq   int64
	Y, H  float64
	On    bool
	Here  bool
	Href  string
	Label string
}

type callScene struct {
	Label      string
	Width      float64
	Height     float64
	HeadHeight float64
	Head       []callText
	HeadPaths  []callPath
	Bands      []callRect
	Hits       []callHit
	Lines      []callPath
	Bars       []callRect
	Paths      []callPath
	Texts      []callText
}

type callLinks struct {
	picked int64
	call   func(seq int64) string
	unfold func(seq int64) string
}

func callNum(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

func callHitLabel(h api.WireHead) string {
	return "Call " + itoa64(h.Seq) + ": " + h.Caller + " to " + h.Target + ", " + h.Method + " " + orElse(h.Path, "(path not kept)") + ", " + callStatusText(h)
}

func (s *callScene) hit(l callLinks, h api.WireHead, y, height float64) {
	on := l.picked == h.Seq
	here := on && !slices.ContainsFunc(s.Hits, func(o callHit) bool { return o.Here })
	s.Hits = append(s.Hits, callHit{Seq: h.Seq, Y: y, H: height, On: on, Here: here, Href: l.call(h.Seq), Label: callHitLabel(h)})
}
