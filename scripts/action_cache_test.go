package scripts

import (
	"regexp"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/ports/porttest"
)

var actionCacheMutations = []porttest.Mutation{
	{"the action warns when the run skipped or dropped the build cache", "drop the ::warning line from action-run.sh", "red: the skipped and dropped runs print no annotation", "TestTheActionWarnsOnASkippedOrDroppedBuildCacheWithoutFailingTheJob"},
	{"the job summary notes a skipped cache even without a report bundle", "drop the cache_summary call before exit 0 in action-run.sh", "red: the skipped run that wrote no summary.json has no warning note", "TestTheActionWarnsOnASkippedOrDroppedBuildCacheWithoutFailingTheJob"},
	{"the annotation cannot carry a second workflow command", "drop the % escape from the ::warning line in action-run.sh", "red: a reason with %0A::error:: reaches the annotation unescaped", "TestTheActionWarnsOnASkippedOrDroppedBuildCacheWithoutFailingTheJob"},
	{"the action reads the cache state only when its input says true", "drop the COCKPIT_BUILD_CACHE check around the cache state in action-run.sh", "red: the run with the input false outputs build-cache=skipped and warns", "TestTheActionWarnsOnASkippedOrDroppedBuildCacheWithoutFailingTheJob"},
}

func TestActionCacheMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "action_cache_test.go", actionCacheMutations)
}

var cacheState = regexp.MustCompile(`(?m)^build-cache=(.*)$`)

func TestTheActionWarnsOnASkippedOrDroppedBuildCacheWithoutFailingTheJob(t *testing.T) {
	const skip = "the docker build driver exports a build cache only when the daemon uses the containerd image store"
	const drop = "app.next/blobs/sha256/10f3a959 holds a value of the run's credentials (1 service checked, 3 new files scanned)"
	prints := func(report bool, lines ...string) string {
		script := "#!/usr/bin/env bash\n"
		for _, line := range lines {
			script += "cat <<'LINE'\n" + line + "\nLINE\n"
		}
		if report {
			script += "while [[ $# -gt 0 ]]; do if [[ $1 = --out ]]; then mkdir -p \"$2\"; echo '{\"verdict\":\"failed\",\"suite\":\"s\",\"commit\":\"0123456789abcdef\"}' > \"$2/summary.json\"; fi; shift; done\n"
		}
		return script + "exit 1\n"
	}
	cases := []struct {
		name, script, input, state, warning string
		report                              bool
	}{
		{"skipped without a report", prints(false, "ok   docker (3ms): runner image cockpit-runner:x; build cache skipped: "+skip, "FAIL build (2s): exit status 1"), "true", "skipped", "The run built without the build cache: " + skip + ".", false},
		{"dropped with a report", prints(true, "ok   build (9s): builder and compose build finished; build cache dropped, the old one stays: "+drop), "true", "dropped", "The build cache gate dropped the new cache and kept the old one: " + drop + ".", true},
		{"passed", prints(true, "ok   build (9s): builder and compose build finished; build cache gate passed: 1 service checked, 6 new files scanned"), "true", "used", "", true},
		{"a reason that tries a second command", prints(false, "ok   docker (3ms): runner image x; build cache skipped: odd%0A::error::planted"), "true", "skipped", "The run built without the build cache: odd%250A::error::planted.", false},
		{"the input false", prints(false, "ok   docker (3ms): runner image x; build cache skipped: "+skip), "false", "", "", false},
	}
	ran := 0
	for _, c := range cases {
		output, summary, log := runActionLog(t, c.script, false, "COCKPIT_BUILD_CACHE="+c.input)
		ran++
		if !strings.Contains(output, "exit-code=1") || !strings.Contains(log, "ok   ") {
			t.Fatalf("%s: canary: the exit code or cockpit's own lines did not come through:\n%s\n%s", c.name, output, log)
		}
		state := ""
		if m := cacheState.FindStringSubmatch(output); m != nil {
			state = m[1]
		}
		if state != c.state {
			t.Errorf("%s: build-cache=%q, want %q", c.name, state, c.state)
		}
		annotations := strings.Count(log, "::warning ")
		if c.warning == "" {
			if annotations != 0 || strings.Contains(summary, "[!WARNING]") {
				t.Errorf("%s: warns although the cache was used or not asked for:\n%s\n%s", c.name, log, summary)
			}
			continue
		}
		if annotations != 1 || !strings.Contains(log, "::warning title=cockpit build cache::"+c.warning+"\n") {
			t.Errorf("%s: want one annotation %q:\n%s", c.name, c.warning, log)
		}
		if strings.Contains(log, "\n::error::") {
			t.Errorf("%s: a reason started a second workflow command:\n%s", c.name, log)
		}
		heading := "## cockpit run: no report bundle"
		if c.report {
			heading = "## cockpit run: failed"
		}
		note := strings.Index(summary, "> [!WARNING]\n> "+strings.ReplaceAll(c.warning, "%25", "%")+"\n")
		if note < 0 || !strings.Contains(summary, heading) || note < strings.Index(summary, heading) {
			t.Errorf("%s: the summary lacks the note after %q:\n%s", c.name, heading, summary)
		}
	}
	if ran != len(cases) || ran != 5 {
		t.Fatalf("ran %d of %d cases", ran, len(cases))
	}
}
