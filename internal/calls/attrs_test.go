package calls

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/contract"
)

var attributeRow = regexp.MustCompile("^\\| `([^`]+)` \\| ([a-z]+) \\| (.+) \\|$")

var readPhrases = map[readAs]string{
	asValue:         "the value",
	asHost:          "its host, without the port",
	asPath:          "its path",
	asProducerValue: "the value, on a `producer` span only",
}

func TestTheAttributeTableMatchesTheCallsDocumentBothWays(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "docs", "calls.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	section := text[strings.Index(text, "## The attributes the calls read"):strings.Index(text, "## How a target is named")]
	var documented []attribute
	for _, line := range strings.Split(section, "\n") {
		m := attributeRow.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		as, found := readAs(0), false
		for k, phrase := range readPhrases {
			if phrase == m[3] {
				as, found = k, true
			}
		}
		if !found {
			t.Fatalf("the document reads %q as %q, which the derivation has no reader for", m[1], m[3])
		}
		documented = append(documented, attribute{key: m[1], field: field(m[2]), as: as})
	}
	if len(documented) != len(attributes) || len(attributes) != 22 {
		t.Fatalf("the document lists %d rows, the derivation reads %d", len(documented), len(attributes))
	}
	checked := 0
	for i := range attributes {
		if documented[i] != attributes[i] {
			t.Errorf("row %d: document %+v, derivation %+v", i+1, documented[i], attributes[i])
		}
		checked++
	}
	used := map[readAs]bool{}
	for _, a := range attributes {
		used[a.as] = true
	}
	if checked != 22 || len(used) != len(readPhrases) {
		t.Fatalf("checked %d rows, %d of %d readers used", checked, len(used), len(readPhrases))
	}
}

func clientServer(t *testing.T, client, server contract.Attrs, clientName, serverName string) Call {
	t.Helper()
	return only(t, derive(
		sp{id: "w3c:c1", service: "orders", kind: contract.SpanKindClient, name: clientName, start: 10, end: 20, attrs: client}.signal(),
		sp{id: "w3c:s1", parent: "w3c:c1", service: "ledger", kind: contract.SpanKindServer, name: serverName, start: 11, end: 19, attrs: server}.signal(),
	))
}

func TestMethodAndStatusReadTheClientSpanFirstAndThePathReadsTheTargetFirst(t *testing.T) {
	c := clientServer(t,
		contract.Attrs{"http.request.method": "get", "url.full": "http://ledger:8080/entries/42?x=1", "http.response.status_code": float64(502), "server.address": "ledger"},
		contract.Attrs{"http.method": "POST", "http.route": "/entries/{id}", "http.status_code": "200"},
		"", "")
	if c.Method != "GET" || c.Path != "/entries/{id}" || c.Status != 502 || c.Address != "ledger" || c.Rule != RuleOtherService {
		t.Fatalf("call %+v", c)
	}
	c = clientServer(t, contract.Attrs{"url.full": "http://ledger:8080/entries/42?x=1"}, contract.Attrs{"http.status_code": "204"}, "", "")
	if c.Method != "" || c.Path != "/entries/42" || c.Status != 204 || c.Address != "ledger" {
		t.Fatalf("second side: %+v", c)
	}
}

func TestACatchAllRouteOfTheTargetLetsThePathTheCallerSentShow(t *testing.T) {
	checked := 0
	for _, route := range []string{"/console/**", "/console/*", "/files/{*rest}", "/console/**?x=1"} {
		c := clientServer(t, contract.Attrs{"url.full": "http://ledger:8080/console/keys?x=1"}, contract.Attrs{"uri": route, "http.target": "/console/keys/7"}, "", "")
		if c.Path != "/console/keys/7" {
			t.Fatalf("route %q: the next key of the target should win, got %q", route, c.Path)
		}
		c = clientServer(t, contract.Attrs{"url.full": "http://ledger:8080/console/keys?x=1"}, contract.Attrs{"uri": route}, "", "")
		if c.Path != "/console/keys" {
			t.Fatalf("route %q: the caller's path should win, got %q", route, c.Path)
		}
		checked++
	}
	c := clientServer(t, contract.Attrs{"url.full": "http://ledger:8080/console/keys"}, contract.Attrs{"http.url": "http://ledger/console/**"}, "", "")
	if c.Path != "/console/keys" {
		t.Fatalf("a catch-all path of a URL of the target should let the caller's path show, got %q", c.Path)
	}
	c = clientServer(t, nil, nil, "http post /console/keys", "GET /console/**")
	if c.Path != "/console/keys" || c.Method != "POST" {
		t.Fatalf("a catch-all word of the target name should let the caller's name show, got %+v", c)
	}
	c = clientServer(t, contract.Attrs{"url.full": "http://ledger:8080/console/keys"}, contract.Attrs{"uri": "/console/{id}/star*"}, "", "")
	if c.Path != "/console/{id}/star*" || checked != 4 {
		t.Fatalf("a route that only contains a star is a route: %q after %d catch-all routes", c.Path, checked)
	}
}

func TestMethodAndPathFallBackToSpanNameWordsAndThenToTheCutName(t *testing.T) {
	c := clientServer(t, nil, nil, "http post", "PATCH /entries/7?y=2 handler")
	if c.Method != "POST" || c.Path != "/entries/7" {
		t.Fatalf("the client name gives the method first: %+v", c)
	}
	c = clientServer(t, nil, contract.Attrs{"http.request.method": "delete"}, "http post", "PATCH /entries/7")
	if c.Method != "DELETE" {
		t.Fatalf("an attribute of the target side wins over the client name: %+v", c)
	}
	c = clientServer(t, nil, nil, "http call", "PATCH /entries/7")
	if c.Method != "PATCH" {
		t.Fatalf("the target name gives the method second: %+v", c)
	}
	long := strings.Repeat("ż", 130)
	c = clientServer(t, nil, nil, "client side", long)
	if c.Method != "" || c.Path != strings.Repeat("ż", 120) {
		t.Fatalf("cut name: %q", c.Path)
	}
	c = clientServer(t, nil, nil, "select entries", "")
	if c.Path != "w3c:s1" {
		t.Fatalf("the target name wins before the client name: %q", c.Path)
	}
}

func TestACutNameLosesTheQueryOfItsUrlWordsAndKeepsAnyOtherQuestionMark(t *testing.T) {
	cases := map[string]string{
		"https://payments/charge?customer=42":            "https://payments/charge",
		"charge https://payments/charge?customer=42 now": "charge https://payments/charge now",
		"lookup /charges/7?customer=42":                  "/charges/7",
		"SELECT * FROM t WHERE id = ?":                   "SELECT * FROM t WHERE id = ?",
	}
	checked := 0
	for name, want := range cases {
		if c := clientServer(t, nil, nil, "", name); c.Path != want {
			t.Errorf("name %q: path %q, want %q", name, c.Path, want)
		}
		checked++
	}
	if checked != 4 {
		t.Fatal("case count")
	}
}

func TestStatusIsAWholeNumberFrom100To599AndAnUnreadableValueFallsToTheNextKey(t *testing.T) {
	cases := []struct {
		attrs contract.Attrs
		want  int
	}{
		{contract.Attrs{"http.response.status_code": float64(404)}, 404},
		{contract.Attrs{"http.status_code": "503"}, 503},
		{contract.Attrs{"status": "200"}, 200},
		{contract.Attrs{"http.response.status_code": float64(200.5), "status": "201"}, 201},
		{contract.Attrs{"http.response.status_code": "CLIENT_ERROR", "http.status_code": float64(418)}, 418},
		{contract.Attrs{"status": float64(99)}, 0},
		{contract.Attrs{"status": float64(600)}, 0},
		{contract.Attrs{"status": "2OO"}, 0},
		{contract.Attrs{"status": " 200"}, 0},
		{contract.Attrs{}, 0},
	}
	for i, tc := range cases {
		if c := clientServer(t, tc.attrs, nil, "c", "s"); c.Status != tc.want {
			t.Errorf("case %d %v: status %d, want %d", i, tc.attrs, c.Status, tc.want)
		}
	}
	if len(cases) != 10 {
		t.Fatal("case count")
	}
}

func TestTheAddressTakesTheFirstReadableKeyAndAUrlGivesItsHostWithoutThePort(t *testing.T) {
	cases := []struct {
		kind  contract.SpanKind
		attrs contract.Attrs
		want  string
	}{
		{contract.SpanKindClient, contract.Attrs{"peer.service": "ledger", "server.address": "ledger-db"}, "ledger"},
		{contract.SpanKindClient, contract.Attrs{"net.peer.name": "mock-psp", "client.name": "psp"}, "mock-psp"},
		{contract.SpanKindClient, contract.Attrs{"url.full": "no host here", "http.url": "https://payments:9443/pay"}, "payments"},
		{contract.SpanKindClient, contract.Attrs{"messaging.destination.name": "orders.events"}, ""},
		{contract.SpanKindProducer, contract.Attrs{"messaging.destination.name": "orders.events"}, "orders.events"},
		{contract.SpanKindProducer, contract.Attrs{"messaging.destination.name": "orders.events", "client.name": "broker"}, "broker"},
	}
	for i, tc := range cases {
		rec := derive(sp{id: "w3c:c1", service: "orders", kind: tc.kind, start: 10, end: 20, attrs: tc.attrs}.signal())
		if c := only(t, rec); c.Address != tc.want || c.Rule != RuleClientLeaf {
			t.Errorf("case %d: address %q, want %q (%+v)", i, c.Address, tc.want, c)
		}
	}
	if len(cases) != 6 {
		t.Fatal("case count")
	}
}

func TestAProducerReadsItsDestinationAsPathAndItsOperationAsMethod(t *testing.T) {
	rec := derive(sp{id: "w3c:p1", service: "orders", kind: contract.SpanKindProducer, start: 10, end: 11,
		attrs: contract.Attrs{"messaging.operation": "publish", "messaging.destination.name": "orders.events"}}.signal())
	c := only(t, rec)
	if c.Method != "PUBLISH" || c.Path != "orders.events" || c.Target != "orders.events" || c.Named != NamedAddressed {
		t.Fatalf("producer %+v", c)
	}
}
