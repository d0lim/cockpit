package api

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/hub/lifecycle"
	"github.com/d0lim/cockpit/internal/mask"
	"github.com/d0lim/cockpit/internal/report"
	"github.com/d0lim/cockpit/internal/signal"
)

type askedSource struct {
	mu        sync.Mutex
	s         *signal.Stream
	asked     map[string][]int64
	destroyed bool
}

func (a *askedSource) Read(id string, req signal.ReadRequest) (signal.ReadResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked[id] = append(a.asked[id], req.After)
	if a.destroyed {
		return signal.ReadResponse{}, signal.ErrRunDestroyed
	}
	return a.s.Read(req)
}

func (a *askedSource) takeAsks(id string) []int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	asks := a.asked[id]
	a.asked[id] = nil
	return asks
}

func (a *askedSource) firstAsk(t *testing.T, id string) int64 {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	asks := a.asked[id]
	a.asked[id] = nil
	if len(asks) == 0 {
		t.Fatalf("no read for %s", id)
	}
	return asks[0]
}

type cacheWorld struct {
	*callsWorld
	src    *askedSource
	reader *Reader
	clock  time.Time
}

func newCacheWorld(t *testing.T, runs int) *cacheWorld {
	t.Helper()
	return newCacheWorldCaps(t, runs, signal.DefaultCaps())
}

func newCacheWorldCaps(t *testing.T, runs int, caps signal.Caps) *cacheWorld {
	t.Helper()
	w := &cacheWorld{callsWorld: newCallsWorldCaps(t, caps), clock: callsBase}
	w.src = &askedSource{s: w.stream, asked: map[string][]int64{}}
	done := lifecycle.State{Phase: lifecycle.Done, Env: lifecycle.EnvUp, Verdict: lifecycle.VerdictPassed}
	for n := 2; n <= runs; n++ {
		w.f.seed(runMeta(n, done, doneUp))
	}
	d := Deps{Store: w.f.st, Scheduler: w.f.sched, Signals: w.src, Mask: func(string) *mask.Masker { return hubMasker(t) }}
	w.reader = &Reader{a: &api{d: d, wires: newWireCache(time.Now), calls: newCallsCache(func() time.Time { return w.clock })}}
	return w
}

func (w *cacheWorld) read(t *testing.T, n int) CallsView {
	t.Helper()
	q := CallsQuery{Scope: WireScopeOutside}
	if n == 1 {
		q = CallsQuery{Scope: WireScopeFlow, Flow: "alpha"}
	}
	v, err := w.reader.Calls(rid(n), q)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestTheCacheReadsOnlyTheSignalsAfterTheLastOneItRead(t *testing.T) {
	w := newCacheWorld(t, 1)
	w.seedRun(t, "x")
	if v := w.read(t, 1); v.Total != 3 || w.src.firstAsk(t, rid(1)) != 0 {
		t.Fatalf("first read %+v", v)
	}
	w.add(t, callSpan("alpha", "a1", 2, 50, "mail", ""))
	v := w.read(t, 1)
	if after := w.src.firstAsk(t, rid(1)); after != 12 || v.Total != 4 {
		t.Fatalf("second read asked after %d and holds %d calls", after, v.Total)
	}
}

func TestTheCacheStartsOverWhenTheRunsSourceMovesToTheBundle(t *testing.T) {
	w := newCacheWorld(t, 1)
	w.seedRun(t, "x")
	if v := w.read(t, 1); v.Source != SourceLive || v.Total != 3 {
		t.Fatalf("live %+v", v)
	}
	bundle := filepath.Join(w.f.runDir(rid(1)), report.DirReport)
	if _, err := w.stream.Freeze(bundle); err != nil {
		t.Fatal(err)
	}
	w.add(t, callSpan("alpha", "a1", 2, 50, "mail", ""))
	w.src.destroyed = true
	v := w.read(t, 1)
	if v.Source != SourceBundle || v.Total != 3 {
		t.Fatalf("the bundle holds the frozen calls only: %+v", v)
	}
	os.RemoveAll(filepath.Join(bundle, signal.Dir))
	if _, err := w.reader.Calls(rid(1), CallsQuery{}); err == nil {
		t.Fatal("canary: every read goes to the source, so a removed copy is not found")
	}
}

func TestTheCacheKeepsFourRunsAndLetsARunGoAfterTenIdleMinutes(t *testing.T) {
	w := newCacheWorld(t, 5)
	w.seedRun(t, "x")
	for n := 1; n <= 5; n++ {
		w.read(t, n)
		w.src.firstAsk(t, rid(n))
		w.clock = w.clock.Add(time.Second)
	}
	w.read(t, 5)
	w.read(t, 1)
	if kept, dropped := w.src.firstAsk(t, rid(5)), w.src.firstAsk(t, rid(1)); kept != 12 || dropped != 0 {
		t.Fatalf("a fifth run drops the oldest: run 5 asked after %d, run 1 after %d", kept, dropped)
	}
	w.clock = w.clock.Add(9 * time.Minute)
	w.read(t, 5)
	if after := w.src.firstAsk(t, rid(5)); after != 12 {
		t.Fatalf("nine idle minutes keep a run: asked after %d", after)
	}
	w.clock = w.clock.Add(11 * time.Minute)
	w.read(t, 5)
	if after := w.src.firstAsk(t, rid(5)); after != 0 {
		t.Fatalf("eleven idle minutes let a run go: asked after %d", after)
	}
}

func (w *cacheWorld) outside(t *testing.T) CallsView {
	t.Helper()
	v, err := w.reader.Calls(rid(1), CallsQuery{Scope: WireScopeOutside})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func leafCall(n int) contract.Signal {
	return svcSpan("w3c:t"+fmt.Sprint(n), "w3c:c"+fmt.Sprint(n), "", "ledger", "POST /entries", contract.SpanKindClient, 10*n, 10*n+5, nil)
}

func logLine(n int) contract.Signal {
	return contract.Signal{Kind: contract.SignalKindEvent, Collector: signal.LogCollector, TSSource: contract.TimeSourceContainer,
		Attrs: contract.Attrs{signal.ContainerAttr: "ledger"}, Event: &contract.EventBody{Body: fmt.Sprintf("line %d", n)}}
}

func TestTheCacheStartsOverWhenTheStreamDropsASpanItAlreadyRead(t *testing.T) {
	caps := signal.DefaultCaps()
	caps.PerService, caps.PerContainer = 2, 1
	w := newCacheWorldCaps(t, 1, caps)
	w.add(t, leafCall(1), leafCall(2))
	if v := w.outside(t); v.Total != 2 || w.src.firstAsk(t, rid(1)) != 0 {
		t.Fatalf("first read %+v", v)
	}
	w.add(t, logLine(1), logLine(2))
	v := w.outside(t)
	asks := w.src.takeAsks(rid(1))
	if v.Total != 2 || len(asks) == 0 || slices.Contains(asks, 0) {
		t.Fatalf("a dropped log line keeps the cache: total %d, asked after %v", v.Total, asks)
	}
	w.add(t, leafCall(3))
	v = w.outside(t)
	asks = w.src.takeAsks(rid(1))
	if v.Total != 2 || v.Dropped != 1 || len(asks) < 2 || asks[0] == 0 || !slices.Contains(asks[1:], 0) {
		t.Fatalf("the quota dropped the first span, so the cache reads again from the start: total %d, dropped %d, asked after %v", v.Total, v.Dropped, asks)
	}
}
