package fakedocker

import (
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/d0lim/cockpit/internal/compose"
)

func (f *Fake) probe(args []string, control bool) compose.Result {
	unsealed := slices.ContainsFunc(args, func(a string) bool { return strings.HasSuffix(a, "-unsealed") })
	codes := []int{1, 1, 1, 1}
	switch {
	case control || unsealed:
		f.knock()
		codes = []int{0, 0, 0, 0}
		if f.OfflineHost {
			codes[0] = 1
		}
	case f.ProbeLeak:
		codes = []int{0, 0, 0, 0}
	}
	return out(probeLines(codes))
}

func (f *Fake) knock() {
	if conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.FormatInt(f.canaryPort.Load(), 10))); err == nil {
		conn.Close()
		time.Sleep(20 * time.Millisecond)
	}
}

func probeLines(codes []int) string {
	lines := make([]string, len(codes))
	for i, rc := range codes {
		lines[i] = fmt.Sprintf("probe=%d rc=%d", i+1, rc)
	}
	return strings.Join(lines, "\n")
}
