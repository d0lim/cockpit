package api

import (
	"sync"
	"time"

	"github.com/d0lim/cockpit/internal/calls"
	"github.com/d0lim/cockpit/internal/signal"
)

const (
	callsCacheSize = 4
	callsCacheIdle = 10 * time.Minute
	callsSpanLimit = 200_000
	callsReadPage  = 10_000
)

type callsRun struct {
	mu      sync.Mutex
	used    time.Time
	source  string
	next    int64
	dropped int64
	lost    int64
	table   *calls.Table
	rec     *calls.Record
	titles  map[wireStepKey]string
}

type callsRead struct {
	rec     *calls.Record
	titles  map[wireStepKey]string
	source  string
	dropped int64
	capped  bool
}

type callsCache struct {
	now  func() time.Time
	mu   sync.Mutex
	runs map[string]*callsRun
}

func newCallsCache(now func() time.Time) *callsCache {
	return &callsCache{now: now, runs: map[string]*callsRun{}}
}

func (c *callsCache) entry(id string) *callsRun {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for k, run := range c.runs {
		if now.Sub(run.used) > callsCacheIdle {
			delete(c.runs, k)
		}
	}
	run := c.runs[id]
	if run == nil {
		run = &callsRun{}
		c.runs[id] = run
	}
	run.used = now
	for len(c.runs) > callsCacheSize {
		oldest, at := "", time.Time{}
		for k, r := range c.runs {
			if k != id && (at.IsZero() || r.used.Before(at)) {
				oldest, at = k, r.used
			}
		}
		delete(c.runs, oldest)
	}
	return run
}

func (c *callsCache) forget(id string, run *callsRun) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.runs[id] == run {
		delete(c.runs, id)
	}
}

func (c *callsCache) read(r *Reader, id string) (callsRead, error) {
	run := c.entry(id)
	run.mu.Lock()
	defer run.mu.Unlock()
	changed, err := run.fold(r, id)
	if err != nil {
		c.forget(id, run)
		return callsRead{}, err
	}
	if changed || run.rec == nil {
		rec := calls.Derive(run.table, id)
		run.rec, run.titles = &rec, r.stepTitles(id)
	}
	return callsRead{rec: run.rec, titles: run.titles, source: run.source, dropped: run.dropped, capped: run.table.Capped()}, nil
}

func (run *callsRun) fold(r *Reader, id string) (bool, error) {
	changed, first := false, true
	for {
		page, source, err := r.signalPage(id, signal.ReadRequest{After: run.next, Limit: callsReadPage})
		if err != nil {
			return false, err
		}
		lost := spanDrops(page.Dropped)
		moved := first && lost != run.lost
		if first {
			run.lost, first = lost, false
		}
		if source != run.source || moved {
			stale := run.next != 0
			run.source, run.next, run.table, changed = source, 0, calls.NewTable(callsSpanLimit), true
			if stale {
				continue
			}
		}
		for _, sig := range page.Signals {
			changed = run.table.Add(sig) || changed
		}
		run.dropped = page.Dropped[signal.ReasonOTLPQuota]
		if page.Next <= run.next {
			return changed, nil
		}
		run.next = page.Next
	}
}

func spanDrops(dropped map[string]int64) int64 {
	var n int64
	for reason, count := range dropped {
		if reason != signal.ReasonContainerQuota {
			n += count
		}
	}
	return n
}
