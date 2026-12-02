package calls

import (
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/mask"
	"github.com/d0lim/cockpit/internal/signal"
)

const (
	carriedA = "00f067aa0ba902b7"
	carriedB = "00f067aa0ba902b8"
	carriedX = "00f067aa0ba902b9"
)

func scenario() []contract.Signal {
	exec := run + "/exec/again"
	return []contract.Signal{
		step("", "alpha", "a1", 0, 100), step("", "alpha", "a2", 100, 200), step(exec, "alpha", "a1", 500, 600),
		runnerCall("", "alpha", "a1", 1, 10, "orders:8080", carriedA),
		runnerCall("", "alpha", "a2", 1, 110, "mock-psp", carriedB),
		runnerCall(exec, "alpha", "a1", 1, 510, "orders", carriedX),
		sp{id: "w3c:s1", parent: "w3c:" + carriedA, service: "orders", kind: server, start: 11, end: 90}.signal(),
		sp{id: "w3c:c1", parent: "w3c:s1", service: "orders", kind: client, start: 20, end: 30, attrs: contract.Attrs{"server.address": "ledger"}}.signal(),
		sp{id: "w3c:l1", parent: "w3c:c1", service: "ledger", kind: server, start: 20, end: 29}.signal(),
		sp{id: "w3c:c2", parent: "w3c:s1", service: "orders", kind: client, start: 20, end: 40, attrs: contract.Attrs{"server.address": "ledger"}}.signal(),
		sp{id: "w3c:p1", parent: "w3c:s1", service: "orders", kind: producer, start: 50, end: 51, attrs: contract.Attrs{"messaging.destination.name": "orders.events"}}.signal(),
		sp{trace: "w3c:t1", id: "w3c:q1", service: "mail", kind: consumer, start: 150, end: 160, links: []contract.SpanLink{{TraceID: run, SpanID: "w3c:p1"}}}.signal(),
		sp{trace: "w3c:t2", id: "w3c:r1", service: "orders", name: "task sweep", start: 120, end: 130}.signal(),
		sp{trace: "w3c:t2", id: "w3c:l2", parent: "w3c:r1", service: "ledger", start: 121, end: 129}.signal(),
		sp{trace: "w3c:t3", id: "w3c:h1", service: "payments", kind: server, start: 250, end: 260}.signal(),
		sp{trace: exec, id: "w3c:x1", parent: "w3c:" + carriedX, service: "orders", kind: server, start: 511, end: 520}.signal(),
		sp{trace: exec, id: "w3c:x2", parent: "w3c:x1", service: "ledger", start: 512, end: 519}.signal(),
	}
}

func reparented(sigs []contract.Signal) []contract.Signal {
	parents := map[string]string{"w3c:" + carriedA: "call:alpha/a1/1", "w3c:" + carriedB: "call:alpha/a2/1"}
	var out []contract.Signal
	for _, s := range sigs {
		if call, ok := parents[s.Span.ParentID]; ok && s.Collector == "otlp" && s.Span.TraceID == run {
			body := *s.Span
			body.ParentID = call
			s.Span, s.Rev = &body, s.Rev+1
			out = append(out, s)
		}
	}
	return out
}

func TestTheCallsAreTheSameBeforeAndAfterTheReportReparentsTheServiceSpans(t *testing.T) {
	m, err := mask.New(mask.Options{Mode: mask.Hub})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := signal.Open(t.TempDir(), signal.Options{Masker: func() *mask.Masker { return m }, Caps: signal.DefaultCaps()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stream.Close() })
	for _, s := range scenario() {
		if _, err := stream.Append(s); err != nil {
			t.Fatal(err)
		}
	}
	read := func() Record {
		page, err := stream.Read(signal.ReadRequest{Limit: 1000})
		if err != nil {
			t.Fatal(err)
		}
		table := NewTable(0)
		for _, s := range page.Signals {
			table.Add(s)
		}
		return Derive(table, run)
	}
	before := read()
	moved, err := signal.Reparent(stream, run, signal.CallParents(contract.Result{Steps: []contract.ResultStep{
		{Flow: "alpha", ID: "a1", Calls: []contract.StepCall{{SpanID: carriedA}}},
		{Flow: "alpha", ID: "a2", Calls: []contract.StepCall{{SpanID: carriedB}}},
	}}))
	if err != nil || moved != 1 {
		t.Fatalf("canary: the report moved %d spans: %v", moved, err)
	}
	after := read()
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("before %+v\nafter  %+v", before, after)
	}
	if len(before.Calls) != 9 || bySpans(t, before, "call:alpha/a1/1", "w3c:s1").Rule != RuleRunnerCall {
		t.Fatalf("canary: the runner call serves through its carried span id: %+v", before.Calls)
	}
}

func TestShuffledArrivalGivesTheSameCallsNumbersAndTies(t *testing.T) {
	sigs := append(scenario(), reparented(scenario())...)
	want := derive(sigs...)
	rng := rand.New(rand.NewPCG(7, 11))
	shuffles := 0
	for range 40 {
		got := append([]contract.Signal(nil), sigs...)
		rng.Shuffle(len(got), func(i, j int) { got[i], got[j] = got[j], got[i] })
		if rec := derive(got...); !reflect.DeepEqual(rec, want) {
			t.Fatalf("shuffle %d: %+v\nwant %+v", shuffles, rec.Calls, want.Calls)
		}
		shuffles++
	}
	if shuffles != 40 || len(want.Calls) != 9 {
		t.Fatalf("%d shuffles over %d calls", shuffles, len(want.Calls))
	}
}

func TestTheHigherRevisionWinsAndATieGoesToTheLaterSeq(t *testing.T) {
	table := NewTable(0)
	add := func(rev int, seq int64, parent string) bool {
		s := sp{id: "w3c:l1", parent: parent, service: "ledger", start: 11, end: 19, rev: rev}.signal()
		s.Seq = seq
		return table.Add(s)
	}
	table.Add(sp{id: "w3c:o1", service: "orders", start: 10, end: 20}.signal())
	if !add(1, 5, "w3c:o1") || add(0, 9, "") || add(1, 5, "") || len(Derive(table, run).Calls) != 1 {
		t.Fatalf("a lower revision or the same record again must not replace the winner")
	}
	if !add(1, 6, "") || len(Derive(table, run).Calls) != 0 {
		t.Fatalf("the same revision at a later seq wins")
	}
}

func TestTheTableStopsTakingNewSpansAtItsLimitButKeepsTakingRevisions(t *testing.T) {
	table := NewTable(2)
	table.Add(sp{id: "w3c:o1", service: "orders", start: 10, end: 20}.signal())
	table.Add(sp{id: "w3c:l1", service: "ledger", start: 11, end: 19}.signal())
	if table.Capped() || table.Add(sp{id: "w3c:m1", service: "mail", start: 12, end: 13}.signal()) || !table.Capped() || table.Len() != 2 {
		t.Fatalf("capped %v len %d", table.Capped(), table.Len())
	}
	if !table.Add(sp{id: "w3c:l1", parent: "w3c:o1", service: "ledger", start: 11, end: 19, rev: 1}.signal()) || len(Derive(table, run).Calls) != 1 {
		t.Fatalf("a revision of a held span still applies past the limit")
	}
}

func TestCallsThatStartTogetherAreNumberedByTraceThenCallerSideThenTargetSide(t *testing.T) {
	sigs := []contract.Signal{
		sp{trace: "w3c:t2", id: "w3c:a", service: "orders", start: 10, end: 20}.signal(),
		sp{trace: "w3c:t2", id: "w3c:b", parent: "w3c:a", service: "ledger", start: 11, end: 19}.signal(),
		sp{trace: "w3c:t1", id: "w3c:z", service: "orders", start: 10, end: 20}.signal(),
		sp{trace: "w3c:t1", id: "w3c:y", parent: "w3c:z", service: "mail", start: 11, end: 19}.signal(),
		sp{trace: "w3c:t1", id: "w3c:x", parent: "w3c:z", service: "ledger", start: 11, end: 19}.signal(),
		sp{trace: "w3c:t1", id: "w3c:c", service: "payments", start: 10, end: 20}.signal(),
		sp{trace: "w3c:t1", id: "w3c:d", parent: "w3c:c", service: "ledger", start: 11, end: 19}.signal(),
	}
	want := []string{"w3c:c>w3c:d", "w3c:z>w3c:x", "w3c:z>w3c:y", "w3c:a>w3c:b"}
	runs := 0
	for range 20 {
		rec := derive(sigs...)
		for i, c := range rec.Calls {
			if got := c.Span + ">" + c.Served; i >= len(want) || got != want[i] || c.Seq != int64(i+1) {
				t.Fatalf("run %d call %d: %s, want %v", runs, i, got, want)
			}
		}
		runs++
	}
	if runs != 20 {
		t.Fatal("run count")
	}
}
