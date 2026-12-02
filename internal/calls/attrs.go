package calls

import (
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/d0lim/cockpit/internal/contract"
)

type field string

const (
	fieldAddress field = "address"
	fieldMethod  field = "method"
	fieldPath    field = "path"
	fieldStatus  field = "status"
)

type readAs uint8

const (
	asValue readAs = iota
	asHost
	asPath
	asProducerValue
)

type attribute struct {
	key   string
	field field
	as    readAs
}

var attributes = []attribute{
	{"peer.service", fieldAddress, asValue},
	{"server.address", fieldAddress, asValue},
	{"net.peer.name", fieldAddress, asValue},
	{"client.name", fieldAddress, asValue},
	{"url.full", fieldAddress, asHost},
	{"http.url", fieldAddress, asHost},
	{"messaging.destination.name", fieldAddress, asProducerValue},
	{"http.request.method", fieldMethod, asValue},
	{"http.method", fieldMethod, asValue},
	{"method", fieldMethod, asValue},
	{"messaging.operation.type", fieldMethod, asValue},
	{"messaging.operation", fieldMethod, asValue},
	{"http.route", fieldPath, asValue},
	{"url.path", fieldPath, asValue},
	{"http.target", fieldPath, asValue},
	{"uri", fieldPath, asValue},
	{"url.full", fieldPath, asPath},
	{"http.url", fieldPath, asPath},
	{"messaging.destination.name", fieldPath, asValue},
	{"http.response.status_code", fieldStatus, asValue},
	{"http.status_code", fieldStatus, asValue},
	{"status", fieldStatus, asValue},
}

var httpMethods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE", "CONNECT"}

type reads struct {
	address, method, path string
	status                int
	nameMethod, namePath  string
}

func readSpan(attrs contract.Attrs, kind contract.SpanKind, name string) reads {
	r := reads{
		address: readText(attrs, kind, fieldAddress), method: strings.ToUpper(readText(attrs, kind, fieldMethod)),
		path: noQuery(readText(attrs, kind, fieldPath)), status: readStatus(attrs),
	}
	r.nameMethod, r.namePath = nameWords(name)
	return r
}

func readRunnerCall(attrs contract.Attrs, name string) reads {
	host, _ := attrs["host"].(string)
	method, _ := attrs["method"].(string)
	path, _ := attrs["path"].(string)
	r := reads{address: withoutPort(host), method: strings.ToUpper(method), path: noQuery(path), status: statusOf(attrs["status"])}
	r.nameMethod, r.namePath = nameWords(name)
	return r
}

func readText(attrs contract.Attrs, kind contract.SpanKind, f field) string {
	for _, a := range attributes {
		if a.field != f {
			continue
		}
		text, _ := attrs[a.key].(string)
		if out := a.read(text, kind); out != "" {
			return out
		}
	}
	return ""
}

func (a attribute) read(text string, kind contract.SpanKind) string {
	out := a.value(text, kind)
	if a.field == fieldPath && catchAll(out) {
		return ""
	}
	return out
}

func (a attribute) value(text string, kind contract.SpanKind) string {
	switch a.as {
	case asHost:
		if u, err := url.Parse(text); err == nil {
			return u.Hostname()
		}
		return ""
	case asPath:
		if u, err := url.Parse(text); err == nil {
			return u.EscapedPath()
		}
		return ""
	case asProducerValue:
		if kind != contract.SpanKindProducer {
			return ""
		}
	}
	return text
}

func readStatus(attrs contract.Attrs) int {
	for _, a := range attributes {
		if a.field != fieldStatus {
			continue
		}
		if n := statusOf(attrs[a.key]); n != 0 {
			return n
		}
	}
	return 0
}

func statusOf(v any) int {
	n := 0
	switch x := v.(type) {
	case float64:
		if x != float64(int(x)) {
			return 0
		}
		n = int(x)
	case int:
		n = x
	case int64:
		n = int(x)
	case string:
		if x == "" || strings.Trim(x, "0123456789") != "" || len(x) > 3 {
			return 0
		}
		n, _ = strconv.Atoi(x)
	}
	if n < 100 || n > 599 {
		return 0
	}
	return n
}

func nameWords(name string) (method, path string) {
	for _, word := range strings.Fields(name) {
		upper := strings.ToUpper(word)
		switch {
		case method == "" && slices.Contains(httpMethods, upper):
			method = upper
		case path == "" && strings.HasPrefix(word, "/") && !catchAll(word):
			path = noQuery(word)
		}
	}
	return method, path
}

func nameWithoutQueries(name string) string {
	words := strings.Split(name, " ")
	for i, word := range words {
		if strings.HasPrefix(word, "/") || strings.Contains(word, "://") {
			words[i] = noQuery(word)
		}
	}
	return strings.Join(words, " ")
}

func noQuery(path string) string {
	path, _, _ = strings.Cut(path, "?")
	return path
}

func withoutPort(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

func cut(name string) string {
	if r := []rune(name); len(r) > nameLimit {
		return string(r[:nameLimit])
	}
	return name
}

func catchAll(path string) bool {
	path, _, _ = strings.Cut(path, "?")
	for _, seg := range strings.Split(path, "/") {
		if seg == "*" || seg == "**" || strings.HasPrefix(seg, "{*") {
			return true
		}
	}
	return false
}
