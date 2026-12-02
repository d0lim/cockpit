package screen

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/hub/api"
	"github.com/d0lim/cockpit/internal/hub/lifecycle"
	"github.com/d0lim/cockpit/internal/hub/store"
	"github.com/d0lim/cockpit/internal/signal"
)

var tracedT0 = time.Date(2026, 10, 19, 1, 0, 0, 0, time.UTC)

func tracedAt(ms int) string {
	return tracedT0.Add(time.Duration(ms) * time.Millisecond).Format(time.RFC3339Nano)
}

func serviceSpan(trace, id, parent, service, name string, kind contract.SpanKind, start, end int, attrs contract.Attrs) contract.Signal {
	all := contract.Attrs{"service": service}
	for k, v := range attrs {
		all[k] = v
	}
	if trace == "" {
		trace = rid(1)
	}
	return contract.Signal{Kind: contract.SignalKindSpan, Collector: signal.OTLPCollector, ID: id, Attrs: all,
		Span: &contract.SpanBody{TraceID: trace, ParentID: parent, Name: name, Start: tracedAt(start), End: tracedAt(end), Status: contract.SpanStatusOK, Kind: kind}}
}

func runnerStep(flow, step string, status contract.StepStatus, start, end int) contract.Signal {
	return contract.Signal{Kind: contract.SignalKindSpan, Collector: signal.RunnerSource, ID: "step:" + flow + "/" + step,
		Attrs: contract.Attrs{"flow": flow, "step": step, "status": string(status)},
		Span:  &contract.SpanBody{TraceID: rid(1), ParentID: "flow:" + flow, Name: step, Start: tracedAt(start), End: tracedAt(end), Status: contract.SpanStatusOK}}
}

func runnerCall(flow, step string, n, start int, host, path string, status int, carried string) contract.Signal {
	attrs := contract.Attrs{"method": "POST", "host": host, "path": path, "status": status}
	if carried != "" {
		attrs["spanId"] = carried
	}
	return contract.Signal{Kind: contract.SignalKindSpan, Collector: signal.RunnerSource, ID: "call:" + flow + "/" + step + "/" + strconv.Itoa(n), Attrs: attrs,
		Span: &contract.SpanBody{TraceID: rid(1), ParentID: "step:" + flow + "/" + step, Name: "POST " + path, Start: tracedAt(start), End: tracedAt(start + 5), Status: contract.SpanStatusOK}}
}

func tracedServiceSpans() []contract.Signal {
	return []contract.Signal{
		serviceSpan("", "w3c:s1", "w3c:00f067aa0ba902b7", "orders", "POST /orders", contract.SpanKindServer, 11, 90, nil),
		serviceSpan("", "w3c:c1", "w3c:s1", "orders", "GET", contract.SpanKindClient, 20, 30, contract.Attrs{"server.address": "ledger"}),
		serviceSpan("", "w3c:l1", "w3c:c1", "ledger", "GET /entries/{id}", contract.SpanKindServer, 21, 29, contract.Attrs{"http.route": "/entries/{id}"}),
		serviceSpan("w3c:t1", "w3c:r1", "", "orders", "task sweep", contract.SpanKindInternal, 250, 260, nil),
		serviceSpan("w3c:t1", "w3c:l2", "w3c:r1", "ledger", "GET /entries", contract.SpanKindServer, 251, 259, nil),
	}
}

func tracedRunnerSpans(secret string) []contract.Signal {
	return []contract.Signal{
		runnerStep("alpha", "a1", contract.StepStatusPassed, 0, 100),
		runnerStep("alpha", "a2", contract.StepStatusFailed, 100, 200),
		runnerStep("beta", "b1", contract.StepStatusPassed, 300, 400),
		runnerCall("alpha", "a1", 1, 10, "orders:8080", "/orders", 201, "00f067aa0ba902b7"),
		runnerCall("alpha", "a2", 1, 110, "psp-"+secret, "/charge/"+secret, 502, ""),
	}
}

func writeTracedSuite(t *testing.T, f *fixture) {
	t.Helper()
	dir := f.runDir(rid(1))
	step := func(id, title string) contract.ManifestStep {
		return contract.ManifestStep{ID: id, Title: title, Kind: contract.StepKindRequest}
	}
	manifest := contract.Manifest{SchemaVersion: contract.RunnerSchemaVersion, Suite: "toy",
		Stages: []contract.ManifestStage{{ID: "basic", Title: "Basic"}},
		Flows: []contract.ManifestFlow{
			{ID: "alpha", Title: "Alpha orders", Stage: "basic", Requires: []string{}, Steps: []contract.ManifestStep{step("a1", "Place an order"), step("a2", "Pay the order"), step("a3", "Ship the order")}},
			{ID: "beta", Title: "Beta", Stage: "basic", Requires: []string{}, Steps: []contract.ManifestStep{step("b1", "Quiet step")}},
		}}
	result := contract.Result{SchemaVersion: contract.RunnerSchemaVersion, Suite: "toy", Complete: true, StartedAt: tracedAt(0),
		Steps: []contract.ResultStep{
			{Flow: "alpha", ID: "a1", Status: contract.StepStatusPassed, Requests: 1},
			{Flow: "alpha", ID: "a2", Status: contract.StepStatusFailed, Requests: 1, Message: "status 502"},
			{Flow: "alpha", ID: "a3", Status: contract.StepStatusSkipped},
			{Flow: "beta", ID: "b1", Status: contract.StepStatusPassed},
		}}
	writeJSON(t, filepath.Join(dir, api.RunnerDir, "manifest.json"), manifest)
	writeJSON(t, filepath.Join(dir, api.RunnerDir, "result.json"), result)
}

func tracedRun(t *testing.T, f *fixture, edit ...func(*store.Meta)) string {
	t.Helper()
	f.seed(runMeta(1, lifecycle.State{Phase: lifecycle.Done, Env: lifecycle.EnvUp, Verdict: lifecycle.VerdictFailed}, append([]func(*store.Meta){doneUp}, edit...)...))
	writeTracedSuite(t, f)
	f.signals.add(tracedServiceSpans()...)
	f.signals.add(tracedRunnerSpans(planted)...)
	return "/runs/" + rid(1)
}
