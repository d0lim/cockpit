package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/hub/lifecycle"
	"github.com/d0lim/cockpit/internal/mask"
	"github.com/d0lim/cockpit/internal/signal"
)

var callsBase = time.Date(2026, 10, 19, 1, 0, 0, 0, time.UTC)

func callsAt(ms int) string {
	return callsBase.Add(time.Duration(ms) * time.Millisecond).Format(time.RFC3339Nano)
}

type callsWorld struct {
	f       *fixture
	stream  *signal.Stream
	learned atomic.Bool
	base    string
}

func newCallsWorld(t *testing.T) *callsWorld {
	t.Helper()
	return newCallsWorldCaps(t, signal.DefaultCaps())
}

func newCallsWorldCaps(t *testing.T, caps signal.Caps) *callsWorld {
	t.Helper()
	w := &callsWorld{}
	masker := func(string) *mask.Masker {
		if w.learned.Load() {
			return hubMasker(t, planted)
		}
		return hubMasker(t)
	}
	var src streamSource
	w.f = newFixture(t, func(d *Deps) { d.Signals, d.Mask = &src, masker })
	w.f.seed(runMeta(1, lifecycle.State{Phase: lifecycle.Done, Env: lifecycle.EnvUp, Verdict: lifecycle.VerdictFailed}, doneUp))
	stream, err := signal.Open(w.f.runDir(rid(1)), signal.Options{Masker: func() *mask.Masker { return masker("") }, Caps: caps})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stream.Close() })
	src.s, w.stream, w.base = stream, stream, "/api/runs/"+rid(1)+"/calls"
	return w
}

func (w *callsWorld) add(t *testing.T, sigs ...contract.Signal) {
	t.Helper()
	for _, s := range sigs {
		if _, err := w.stream.Append(s); err != nil {
			t.Fatal(err)
		}
	}
}

func svcSpan(trace, id, parent, service, name string, kind contract.SpanKind, start, end int, attrs contract.Attrs) contract.Signal {
	all := contract.Attrs{"service": service}
	for k, v := range attrs {
		all[k] = v
	}
	if trace == "" {
		trace = rid(1)
	}
	return contract.Signal{Kind: contract.SignalKindSpan, Collector: signal.OTLPCollector, ID: id, Attrs: all,
		Span: &contract.SpanBody{TraceID: trace, ParentID: parent, Name: name, Start: callsAt(start), End: callsAt(end), Status: contract.SpanStatusOK, Kind: kind}}
}

func stepSpan(flow, step string, status contract.StepStatus, start, end int) contract.Signal {
	return contract.Signal{Kind: contract.SignalKindSpan, Collector: signal.RunnerSource, ID: "step:" + flow + "/" + step,
		Attrs: contract.Attrs{"flow": flow, "step": step, "status": string(status)},
		Span:  &contract.SpanBody{TraceID: rid(1), ParentID: "flow:" + flow, Name: step, Start: callsAt(start), End: callsAt(end), Status: contract.SpanStatusOK}}
}

func callSpan(flow, step string, n, start int, host, carried string) contract.Signal {
	attrs := contract.Attrs{"method": "POST", "host": host, "path": "/orders", "status": 201}
	if carried != "" {
		attrs["spanId"] = carried
	}
	return contract.Signal{Kind: contract.SignalKindSpan, Collector: signal.RunnerSource, ID: "call:" + flow + "/" + step + "/" + strconv.Itoa(n), Attrs: attrs,
		Span: &contract.SpanBody{TraceID: rid(1), ParentID: "step:" + flow + "/" + step, Name: "POST /orders", Start: callsAt(start), End: callsAt(start + 5), Status: contract.SpanStatusOK}}
}

func (w *callsWorld) seedRun(t *testing.T, secret string) {
	t.Helper()
	w.add(t,
		svcSpan("", "w3c:s1", "w3c:00f067aa0ba902b7", "orders", "POST /orders", contract.SpanKindServer, 11, 90, nil),
		svcSpan("", "w3c:c1", "w3c:s1", "orders", "GET", contract.SpanKindClient, 20, 30, contract.Attrs{"server.address": "ledger"}),
		svcSpan("", "w3c:l1", "w3c:c1", "ledger", "GET /entries", contract.SpanKindServer, 21, 29, contract.Attrs{"http.route": "/entries/" + secret}),
		svcSpan("w3c:t1", "w3c:r1", "", "orders", "task sweep "+secret, "", 250, 260, nil),
		svcSpan("w3c:t1", "w3c:l2", "w3c:r1", "ledger", "GET /entries", contract.SpanKindServer, 251, 259, nil),
		svcSpan("", "w3c:s3", "call:beta/b1/1", "orders", "POST /orders", contract.SpanKindServer, 311, 320, nil),
	)
	w.add(t,
		stepSpan("alpha", "a1", contract.StepStatusPassed, 0, 100),
		stepSpan("alpha", "a2-"+secret, contract.StepStatusFailed, 100, 200),
		stepSpan("beta", "b1", contract.StepStatusPassed, 300, 400),
		callSpan("alpha", "a1", 1, 10, "orders:8080", "00f067aa0ba902b7"),
		callSpan("alpha", "a2-"+secret, 1, 110, "psp-"+secret, ""),
		callSpan("beta", "b1", 1, 310, "orders", ""),
	)
	writeCallsManifest(t, w.f.runDir(rid(1)), secret)
}

func writeCallsManifest(t *testing.T, dir, secret string) {
	t.Helper()
	e2e := filepath.Join(dir, RunnerDir)
	os.MkdirAll(e2e, 0o700)
	step := func(id, title string) contract.ManifestStep {
		return contract.ManifestStep{ID: id, Title: title, Kind: contract.StepKindRequest}
	}
	manifest := contract.Manifest{SchemaVersion: contract.RunnerSchemaVersion, Suite: "toy", Stages: []contract.ManifestStage{{ID: "basic", Title: "Basic"}},
		Flows: []contract.ManifestFlow{
			{ID: "alpha", Title: "Alpha", Stage: "basic", Requires: []string{}, Steps: []contract.ManifestStep{step("a1", "Place an order"), step("a2-"+secret, "Pay "+secret)}},
			{ID: "beta", Title: "Beta", Stage: "basic", Requires: []string{}, Steps: []contract.ManifestStep{step("b1", "Refund")}},
		}}
	raw, _ := json.Marshal(manifest)
	os.WriteFile(filepath.Join(e2e, "manifest.json"), raw, 0o600)
}
