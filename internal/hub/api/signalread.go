package api

import (
	"errors"
	"net/http"
	"path/filepath"

	"github.com/d0lim/cockpit/internal/report"
	"github.com/d0lim/cockpit/internal/signal"
)

func (r *Reader) Signals(id string, after int64, limit int) (SignalsView, error) {
	v, err := r.a.runByID(id)
	if err != nil {
		return SignalsView{}, err
	}
	resp, source, err := r.signalPage(v.ID, signal.ReadRequest{After: after, Limit: min(limit, maxSignalRead)})
	if err != nil {
		return SignalsView{}, err
	}
	view := SignalsView{ReadResponse: resp, Source: source, Collectors: []CollectorState{}}
	if source == SourceLive {
		view.Collectors = r.Collectors(v.ID)
	}
	return view, nil
}

func (r *Reader) signalPage(id string, req signal.ReadRequest) (signal.ReadResponse, string, error) {
	if r.a.d.Signals == nil {
		return signal.ReadResponse{}, "", &Problem{Status: http.StatusConflict, Code: CodeNotAvailable, Message: "this hub has no signal store"}
	}
	resp, err := r.a.d.Signals.Read(id, req)
	switch {
	case errors.Is(err, signal.ErrRunDestroyed):
		resp, err = r.frozenPage(id, req)
		return resp, SourceBundle, err
	case errors.Is(err, signal.ErrReadRefused):
		return signal.ReadResponse{}, "", &Problem{Status: http.StatusConflict, Code: CodeReadRefused, Message: "signal reads are refused for this run"}
	case err != nil:
		return signal.ReadResponse{}, "", err
	}
	return resp, SourceLive, nil
}

func (r *Reader) frozenPage(id string, req signal.ReadRequest) (signal.ReadResponse, error) {
	dir, err := r.a.runDir(id)
	if err != nil {
		return signal.ReadResponse{}, err
	}
	if r.a.d.Mask == nil {
		return signal.ReadResponse{}, &Problem{Status: http.StatusConflict, Code: CodeNotAvailable, Message: "no run masker: the frozen signals are not served"}
	}
	resp, err := signal.ReadFrozen(filepath.Join(dir, report.DirReport), r.a.d.Mask(id), req)
	if errors.Is(err, signal.ErrNoFrozenCopy) {
		return signal.ReadResponse{}, notFound("the run was destroyed and its report bundle holds no frozen signals")
	}
	return resp, err
}
