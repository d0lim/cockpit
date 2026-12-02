package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/d0lim/cockpit/internal/calls"
	"github.com/d0lim/cockpit/internal/hub/lifecycle"
	"github.com/d0lim/cockpit/internal/mask"
	"github.com/d0lim/cockpit/internal/report"
	"github.com/d0lim/cockpit/internal/signal"
)

func getCalls(t *testing.T, f *fixture, path string) CallsView {
	t.Helper()
	status, raw := f.get(path)
	if status != http.StatusOK {
		t.Fatalf("%s: %d %s", path, status, raw)
	}
	validate(t, reflect.TypeFor[CallsView](), raw)
	var v CallsView
	json.Unmarshal(raw, &v)
	return v
}

func callSeqs(v CallsView) []int64 {
	out := []int64{}
	for _, c := range v.Calls {
		out = append(out, c.Seq)
	}
	return out
}

func TestTheCallsViewListsTargetsStepsAndPicksTheFailedStepByDefault(t *testing.T) {
	w := newCallsWorld(t)
	w.seedRun(t, "x")
	v := getCalls(t, w.f, w.base)
	if v.Source != SourceLive || !v.Tied || v.Spans != 6 || v.Kindless != 1 || v.Capped || v.Outside != 1 || len(v.Steps) != 3 {
		t.Fatalf("view %+v", v)
	}
	wantTargets := []CallsTarget{{Name: "orders", Calls: 2}, {Name: "ledger", Calls: 2}, {Name: "psp-x", Calls: 1, Untraced: true}}
	if !reflect.DeepEqual(v.Targets, wantTargets) {
		t.Fatalf("targets %+v", v.Targets)
	}
	if a1 := v.Steps[0]; a1.Title != "Place an order" || a1.Exact != 1 || a1.Traced != 1 || a1.Status != "passed" {
		t.Fatalf("step %+v", a1)
	}
	if v.Scope != WireScopeStep || v.Flow != "alpha" || v.Step != "a2-x" || !reflect.DeepEqual(callSeqs(v), []int64{3}) || v.Total != 1 {
		t.Fatalf("default selection %s %s %s %v", v.Scope, v.Flow, v.Step, callSeqs(v))
	}
	head := v.Calls[0]
	if head.Caller != calls.RunnerCaller || head.Target != "psp-x" || head.Named != calls.NamedAddressed || head.Method != "POST" || head.Status != 201 || head.DurationMs != 5 || head.Step != "a2-x" {
		t.Fatalf("head %+v", head)
	}
}

func TestTheCallsSelectionTakesAStepAFlowTheOutsideATargetAndAPage(t *testing.T) {
	w := newCallsWorld(t)
	w.seedRun(t, "x")
	cases := map[string][]int64{
		"?flow=alpha&step=a1":                      {1, 2},
		"?scope=flow&flow=alpha":                   {1, 2, 3},
		"?scope=outside":                           {4},
		"?scope=flow&flow=alpha&target=ledger":     {2},
		"?scope=flow&flow=alpha&limit=1&offset=1":  {2},
		"?flow=beta&step=b1&target=orders":         {5},
		"?scope=flow&flow=alpha&offset=9":          {},
		"?scope=outside&target=ledger&limit=99999": {4},
	}
	for query, want := range cases {
		if got := callSeqs(getCalls(t, w.f, w.base+query)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", query, got, want)
		}
	}
	if v := getCalls(t, w.f, w.base+"?scope=flow&flow=alpha&limit=1"); v.Total != 3 || v.Limit != 1 || v.Scope != WireScopeFlow {
		t.Fatalf("page %+v", v)
	}
	if len(cases) != 8 {
		t.Fatal("case count")
	}
}

func TestTheCallsRoutesRefuseBadQueriesAndAnswerNotFoundForWhatTheRunDoesNotHold(t *testing.T) {
	w := newCallsWorld(t)
	w.seedRun(t, "x")
	cases := map[string]int{
		w.base + "?flow=alpha":               http.StatusBadRequest,
		w.base + "?scope=everything":         http.StatusBadRequest,
		w.base + "?scope=outside&flow=alpha": http.StatusBadRequest,
		w.base + "?offset=-1":                http.StatusBadRequest,
		w.base + "/nope":                     http.StatusBadRequest,
		w.base + "/-1":                       http.StatusBadRequest,
		w.base + "?flow=alpha&step=ghost":    http.StatusNotFound,
		w.base + "?scope=flow&flow=ghost":    http.StatusNotFound,
		w.base + "?target=ghost":             http.StatusNotFound,
		w.base + "/0":                        http.StatusNotFound,
		w.base + "/6":                        http.StatusNotFound,
		"/api/runs/" + rid(9) + "/calls":     http.StatusNotFound,
		w.base + "/5":                        http.StatusOK,
		w.base + "?flow=beta&step=b1":        http.StatusOK,
	}
	for path, want := range cases {
		if status, body := w.f.get(path); status != want {
			t.Errorf("%s: %d, want %d: %s", path, status, want, body)
		}
	}
	if len(cases) != 14 {
		t.Fatal("case count")
	}
}

func TestTheTracedCallViewNamesItsStepAndSaysWhy(t *testing.T) {
	w := newCallsWorld(t)
	w.seedRun(t, "x")
	status, raw := w.f.get(w.base + "/2")
	doc := validate(t, reflect.TypeFor[TracedCallView](), raw)
	var v TracedCallView
	json.Unmarshal(raw, &v)
	if status != http.StatusOK || v.Flow != "alpha" || v.Step != "a1" || v.Head.Link != calls.LinkTraced || v.Head.Parent != 1 || v.Head.Depth != 1 || v.Head.Path != "/entries/x" {
		t.Fatalf("view %d %s", status, raw)
	}
	if v.Why != "The span chain of this call leads to call 1 (cockpit-runner to orders). It is listed under step alpha › a1." || doc["id"] != rid(1) {
		t.Fatalf("why %q", v.Why)
	}
	_, raw = w.f.get(w.base + "/4")
	var outside TracedCallView
	if json.Unmarshal(raw, &outside) != nil || outside.Flow != "" || outside.Head.Link != calls.LinkBackground || outside.Head.Root != "task sweep x" {
		t.Fatalf("an outside call names no step: %s", raw)
	}
}

func TestBeforeTheReportEveryCallIsOutsideAndAStepIsNotFound(t *testing.T) {
	w := newCallsWorld(t)
	w.add(t, svcSpan("", "w3c:s1", "w3c:00f067aa0ba902b7", "orders", "POST /orders", "server", 11, 90, nil))
	v := getCalls(t, w.f, w.base)
	if v.Tied || len(v.Steps) != 0 || v.Outside != 1 || v.Scope != WireScopeOutside || len(v.Calls) != 1 || v.Calls[0].Caller != calls.RunnerCaller || v.Calls[0].Link != calls.LinkNone {
		t.Fatalf("view %+v", v)
	}
	if status, _ := w.f.get(w.base + "?flow=alpha&step=a1"); status != http.StatusNotFound {
		t.Fatalf("a step before the report: %d", status)
	}
	w.seedRun(t, "x")
	if v := getCalls(t, w.f, w.base); !v.Tied || v.Outside != 1 {
		t.Fatalf("the next read after the report ties the calls: %+v", v)
	}
}

func TestTheCallsRoutesAnswerConflictWithoutAMaskerOrSignalsAndWhenReadsAreRefused(t *testing.T) {
	done := lifecycle.State{Phase: lifecycle.Done, Env: lifecycle.EnvUp, Verdict: lifecycle.VerdictPassed}
	noMask := newFixture(t, func(d *Deps) { d.Signals = destroyedSource{} })
	noMask.seed(runMeta(1, done, doneUp))
	noSignals := newFixture(t, func(d *Deps) { d.Mask = func(string) *mask.Masker { return hubMasker(t) } })
	noSignals.seed(runMeta(1, done, doneUp))
	w := newCallsWorld(t)
	w.seedRun(t, "x")
	if v := getCalls(t, w.f, w.base); len(v.Calls) != 1 {
		t.Fatalf("canary: the run reads before the refusal: %+v", v)
	}
	w.stream.RefuseReads("redaction failed")
	cases := []struct {
		f    *fixture
		path string
		code string
	}{
		{noMask, "/api/runs/" + rid(1) + "/calls", CodeNotAvailable},
		{noMask, "/api/runs/" + rid(1) + "/calls/1", CodeNotAvailable},
		{noSignals, "/api/runs/" + rid(1) + "/calls", CodeNotAvailable},
		{w.f, w.base, CodeReadRefused},
		{w.f, w.base + "/1", CodeReadRefused},
	}
	for _, tc := range cases {
		status, raw := tc.f.get(tc.path)
		var p Problem
		if json.Unmarshal(raw, &p); status != http.StatusConflict || p.Code != tc.code {
			t.Errorf("%s: %d %s, want %s", tc.path, status, raw, tc.code)
		}
	}
}

func TestADestroyedRunReadsItsCallsFromTheBundleCopyAndOneWithoutACopyIsNotFound(t *testing.T) {
	f := newFixture(t, func(d *Deps) {
		d.Signals = destroyedSource{}
		d.Mask = func(string) *mask.Masker { return hubMasker(t) }
	})
	gone := lifecycle.State{Phase: lifecycle.Done, Env: lifecycle.EnvDestroyed, Verdict: lifecycle.VerdictPassed}
	f.seed(runMeta(1, gone, doneUp))
	f.seed(runMeta(2, gone, doneUp))
	copyDir := filepath.Join(f.runDir(rid(1)), report.DirReport, signal.Dir)
	os.MkdirAll(copyDir, 0o700)
	var lines []byte
	for i, s := range []any{stepSpan("alpha", "a1", "passed", 0, 100), callSpan("alpha", "a1", 1, 10, "orders", ""), svcSpan("", "w3c:s1", "call:alpha/a1/1", "orders", "POST /orders", "server", 11, 20, nil)} {
		raw, _ := json.Marshal(s)
		var m map[string]any
		json.Unmarshal(raw, &m)
		m["seq"], m["ts"], m["tsSource"] = i+1, callsAt(i), "host"
		raw, _ = json.Marshal(m)
		lines = append(append(lines, raw...), '\n')
	}
	os.WriteFile(filepath.Join(copyDir, "stream.jsonl"), lines, 0o600)
	v := getCalls(t, f, "/api/runs/"+rid(1)+"/calls")
	if v.Source != SourceBundle || !v.Tied || len(v.Calls) != 1 || v.Calls[0].Served != "w3c:s1" || v.Calls[0].Link != calls.LinkExact {
		t.Fatalf("bundle view %+v", v)
	}
	if status, raw := f.get("/api/runs/" + rid(2) + "/calls"); status != http.StatusNotFound {
		t.Fatalf("a destroyed run without a copy: %d %s", status, raw)
	}
}
