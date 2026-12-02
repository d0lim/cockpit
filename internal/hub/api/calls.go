package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/d0lim/cockpit/internal/calls"
	"github.com/d0lim/cockpit/internal/contract"
)

type CallsQuery struct {
	Flow, Step, Scope, Target string
	Offset, Limit             int
}

type CallsTarget struct {
	Name     string `json:"name"`
	Calls    int    `json:"calls"`
	Untraced bool   `json:"untraced,omitempty"`
}

type CallsStep struct {
	Flow       string              `json:"flow"`
	Step       string              `json:"step"`
	Title      string              `json:"title,omitempty"`
	Status     contract.StepStatus `json:"status,omitempty"`
	Exact      int                 `json:"exact"`
	Traced     int                 `json:"traced"`
	Background int                 `json:"background"`
	Time       int                 `json:"time"`
}

type TracedCall struct {
	Seq        int64               `json:"seq"`
	Caller     string              `json:"caller"`
	Target     string              `json:"target"`
	Named      calls.Naming        `json:"named"`
	Method     string              `json:"method,omitempty"`
	Path       string              `json:"path,omitempty"`
	Status     int                 `json:"status"`
	Outcome    contract.SpanStatus `json:"outcome"`
	Started    time.Time           `json:"started"`
	Finished   time.Time           `json:"finished,omitzero"`
	DurationMs int64               `json:"durationMs"`
	Link       calls.LinkKind      `json:"link"`
	Parent     int64               `json:"parent,omitempty"`
	Root       string              `json:"root,omitempty"`
	Step       string              `json:"step,omitempty"`
	Exec       string              `json:"exec,omitempty"`
	Depth      int                 `json:"depth,omitempty"`
	Trace      string              `json:"trace"`
	Span       string              `json:"span,omitempty"`
	Served     string              `json:"served,omitempty"`
}

type CallsView struct {
	ID       string        `json:"id"`
	Source   string        `json:"source"`
	Tied     bool          `json:"tied"`
	Spans    int           `json:"spans"`
	Kindless int           `json:"kindless"`
	Dropped  int64         `json:"dropped"`
	Capped   bool          `json:"capped"`
	Targets  []CallsTarget `json:"targets"`
	Steps    []CallsStep   `json:"steps"`
	Outside  int           `json:"outside"`
	Scope    string        `json:"scope,omitempty"`
	Flow     string        `json:"flow,omitempty"`
	Step     string        `json:"step,omitempty"`
	Calls    []TracedCall  `json:"calls"`
	Total    int           `json:"total"`
	Offset   int           `json:"offset"`
	Limit    int           `json:"limit"`
}

type TracedCallView struct {
	ID   string     `json:"id"`
	Head TracedCall `json:"head"`
	Flow string     `json:"flow,omitempty"`
	Step string     `json:"step,omitempty"`
	Why  string     `json:"why"`
}

func (r *Reader) tracedCalls(id string) (string, callsRead, *textMask, error) {
	v, err := r.a.runByID(id)
	if err != nil {
		return "", callsRead{}, nil, err
	}
	if r.a.d.Mask == nil {
		return "", callsRead{}, nil, &Problem{Status: http.StatusConflict, Code: CodeNotAvailable, Message: "no run masker: the traced calls are not served"}
	}
	read, err := r.a.calls.read(r, v.ID)
	if err != nil {
		return "", callsRead{}, nil, err
	}
	m := newTextMask(r.a.d.Mask(v.ID))
	return v.ID, read, &m, nil
}

func (r *Reader) TracedCall(id string, seq int64) (TracedCallView, error) {
	id, read, m, err := r.tracedCalls(id)
	if err != nil {
		return TracedCallView{}, err
	}
	rec := read.rec
	if seq < 1 || seq > int64(len(rec.Calls)) {
		return TracedCallView{}, notFound("this run has no call " + strconv.FormatInt(seq, 10))
	}
	i := int(seq - 1)
	view := TracedCallView{ID: id, Head: tracedHead(rec, i, m), Why: m.text(rec.Why(i))}
	if s := rec.Calls[i].Step; s != calls.NoStep {
		view.Flow, view.Step = m.text(rec.Steps[s].Flow), m.text(rec.Steps[s].Step)
	}
	return view, nil
}

func tracedHead(rec *calls.Record, i int, m *textMask) TracedCall {
	c := rec.Calls[i]
	head := TracedCall{
		Seq: c.Seq, Caller: m.text(c.Caller), Target: m.text(c.Target), Named: c.Named, Method: m.text(c.Method), Path: m.text(c.Path),
		Status: c.Status, Outcome: c.Outcome, Started: c.Started, Finished: c.Finished, Link: c.Link, Parent: c.Parent,
		Root: m.text(c.Root), Exec: m.text(c.Exec.Name), Depth: c.Depth, Trace: m.text(c.Trace), Span: m.text(c.Span), Served: m.text(c.Served),
	}
	if !c.Finished.IsZero() {
		head.DurationMs = c.Finished.Sub(c.Started).Milliseconds()
	}
	if c.Step != calls.NoStep {
		head.Step = m.text(rec.Steps[c.Step].Step)
	}
	return head
}

func (a *api) callsView(w http.ResponseWriter, r *http.Request) error {
	offset, err := intParam(r, "offset", 0)
	if err != nil {
		return err
	}
	limit, err := intParam(r, "limit", 0)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	view, err := a.reader().Calls(r.PathValue("id"), CallsQuery{
		Flow: q.Get("flow"), Step: q.Get("step"), Scope: q.Get("scope"), Target: q.Get("target"),
		Offset: int(min(offset, 1<<31-1)), Limit: int(min(limit, wirePageMax)),
	})
	if err != nil {
		return err
	}
	writeJSON(a.log(), w, http.StatusOK, view)
	return nil
}

func (a *api) tracedCall(w http.ResponseWriter, r *http.Request) error {
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil || seq < 0 {
		return badRequest("seq is a non-negative integer")
	}
	view, err := a.reader().TracedCall(r.PathValue("id"), seq)
	if err != nil {
		return err
	}
	writeJSON(a.log(), w, http.StatusOK, view)
	return nil
}
