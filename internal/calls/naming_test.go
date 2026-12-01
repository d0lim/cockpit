package calls

import (
	"testing"

	"github.com/d0lim/cockpit/internal/contract"
)

func sent(id, service string, start int, attrs contract.Attrs) contract.Signal {
	return sp{id: id, service: service, kind: client, start: start, end: start + 5, attrs: attrs}.signal()
}

func servedBy(id, parent, service string, start int) contract.Signal {
	return sp{id: id, parent: parent, service: service, kind: server, start: start, end: start + 3}.signal()
}

func TestATargetIsNamedServedThenAliasThenAddressedThenNone(t *testing.T) {
	rec := derive(
		sent("w3c:c1", "orders", 10, contract.Attrs{"server.address": "ledger-host"}),
		servedBy("w3c:s1", "w3c:c1", "ledger", 11),
		sent("w3c:c2", "orders", 20, contract.Attrs{"server.address": "LEDGER-HOST"}),
		sent("w3c:c3", "orders", 30, contract.Attrs{"server.address": "mock-psp"}),
		sent("w3c:c4", "orders", 40, nil),
	)
	want := map[string]struct {
		named  Naming
		target string
	}{
		"w3c:c1": {NamedServed, "ledger"}, "w3c:c2": {NamedAlias, "ledger"}, "w3c:c3": {NamedAddressed, "mock-psp"}, "w3c:c4": {NamedNone, ""},
	}
	checked := 0
	for _, c := range rec.Calls {
		w, ok := want[c.Span]
		if !ok || c.Named != w.named || c.Target != w.target {
			t.Errorf("call %s: %s %q, want %+v", c.Span, c.Named, c.Target, w)
		}
		checked++
	}
	if checked != 4 {
		t.Fatalf("checked %d calls", checked)
	}
}

func TestAnAliasLearnedFromALaterCallNamesAnEarlierCall(t *testing.T) {
	rec := derive(
		sent("w3c:c1", "orders", 10, contract.Attrs{"peer.service": "ledger-host"}),
		sent("w3c:c2", "orders", 50, contract.Attrs{"peer.service": "ledger-host"}),
		servedBy("w3c:s2", "w3c:c2", "ledger", 51),
	)
	if c := rec.Calls[0]; c.Span != "w3c:c1" || c.Named != NamedAlias || c.Target != "ledger" {
		t.Fatalf("first call %+v", c)
	}
}

func TestAnAddressTaughtTwoServicesIsNoAlias(t *testing.T) {
	rec := derive(
		sent("w3c:c1", "orders", 10, contract.Attrs{"server.address": "gateway"}),
		servedBy("w3c:s1", "w3c:c1", "ledger", 11),
		sent("w3c:c2", "orders", 20, contract.Attrs{"server.address": "gateway"}),
		servedBy("w3c:s2", "w3c:c2", "mail", 21),
		sent("w3c:c3", "orders", 30, contract.Attrs{"server.address": "gateway"}),
	)
	if c := bySpans(t, rec, "w3c:c3", ""); c.Named != NamedAddressed || c.Target != "gateway" {
		t.Fatalf("call %+v", c)
	}
}

func TestAHarnessAddressIsNeverAnAliasSoTheServedNameWinsAndTheRestReadTheAddress(t *testing.T) {
	rec := derive(
		sent("w3c:c1", "orders", 10, contract.Attrs{"client.name": "cockpit-wire"}),
		servedBy("w3c:s1", "w3c:c1", "ledger", 11),
		sent("w3c:c2", "orders", 20, contract.Attrs{"client.name": "Cockpit-Wire"}),
	)
	if c := bySpans(t, rec, "w3c:c1", "w3c:s1"); c.Named != NamedServed || c.Target != "ledger" || c.Address != "cockpit-wire" {
		t.Fatalf("served %+v", c)
	}
	if c := bySpans(t, rec, "w3c:c2", ""); c.Named != NamedAddressed || c.Target != "Cockpit-Wire" {
		t.Fatalf("a call to a service that exports nothing reads the harness address: %+v", c)
	}
	canary := derive(
		sent("w3c:c1", "orders", 10, contract.Attrs{"client.name": "wire"}),
		servedBy("w3c:s1", "w3c:c1", "ledger", 11),
		sent("w3c:c2", "orders", 20, contract.Attrs{"client.name": "wire"}),
	)
	if c := bySpans(t, canary, "w3c:c2", ""); c.Named != NamedAlias {
		t.Fatalf("canary: the same address without the prefix is an alias: %+v", c)
	}
}

func TestTargetsListEachNameInTheOrderOfItsFirstCallAndMarkTheUntraced(t *testing.T) {
	rec := derive(
		sent("w3c:c1", "orders", 10, contract.Attrs{"server.address": "mock-psp"}),
		sent("w3c:c2", "orders", 20, contract.Attrs{"server.address": "ledger-host"}),
		servedBy("w3c:s2", "w3c:c2", "ledger", 21),
		sent("w3c:c3", "orders", 30, contract.Attrs{"server.address": "ledger-host"}),
		sent("w3c:c4", "orders", 40, nil),
		sent("w3c:c5", "orders", 50, contract.Attrs{"server.address": "mock-psp"}),
	)
	want := []Target{{Name: "mock-psp", Calls: 2, Untraced: true}, {Name: "ledger", Calls: 2}, {Name: "", Calls: 1, Untraced: true}}
	if len(rec.Targets) != len(want) {
		t.Fatalf("targets %+v", rec.Targets)
	}
	for i := range want {
		if rec.Targets[i] != want[i] {
			t.Errorf("target %d: %+v, want %+v", i, rec.Targets[i], want[i])
		}
	}
}
