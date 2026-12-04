package headless

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/d0lim/cockpit/internal/buildcache"
	"github.com/d0lim/cockpit/internal/compose"
	"github.com/d0lim/cockpit/internal/contract"
	hubstages "github.com/d0lim/cockpit/internal/hub/stages"
	"github.com/d0lim/cockpit/internal/seal"
)

const (
	unsealFile     = "unsealed.yaml"
	unsealOverride = "networks:\n  default:\n    internal: false\n"
)

func (r *run) build(ctx context.Context) (string, error) {
	const done = "builder and compose build finished"
	if !r.opts.BuildCache.Set() {
		if err := r.env.Build(ctx); err != nil {
			return "", err
		}
		if r.noCache != "" {
			r.logger.Warn("the build cache is skipped", "run", r.meta.ID, "reason", r.noCache)
			return done + "; build cache skipped: " + r.noCache, nil
		}
		return done, nil
	}
	res, err := r.opts.BuildCache.Run(ctx, r.env.Build, r.env.Masker.Finder())
	if err != nil {
		return "", err
	}
	if d := res.Dropped; d != nil {
		r.logger.Warn("the build cache gate dropped the new cache", "run", r.meta.ID, "service", d.Service, "file", r.mask(d.File), "reason", r.mask(d.Reason))
	}
	return done + "; " + res.String(), nil
}

func (r *run) checkCacheExport(ctx context.Context) string {
	if !r.opts.BuildCache.Set() {
		return ""
	}
	if ok, why := compose.CacheExport(ctx, r.deps.Docker); !ok {
		r.noCache, r.opts.BuildCache, r.env.BuildCache = why, buildcache.Dir{}, buildcache.Dir{}
		return "; build cache skipped: " + why
	}
	return ""
}

func (r *run) sealProbes(ctx context.Context) (string, error) {
	accepted, err := r.env.SealProbes(ctx)
	if err == nil && r.loaded.Declaration.NetworkLevel() == contract.NetworkOpen {
		return fmt.Sprintf("network open: the probes did not run; %s written", seal.FileName), nil
	}
	results := r.env.Probes
	verdict := seal.Verdict(append(slices.Clone(r.env.Static), results...))
	skippedNote := ""
	if skipped := seal.SkippedControls(results); len(skipped) > 0 {
		skippedNote = "; " + seal.SkipNote(skipped)
		r.logger.Warn("a seal control did not reach outside and was skipped", "run", r.meta.ID, "controls", skipped)
	}
	detail := fmt.Sprintf("%s: probe %d/4 blocked, control %d/4 reached, canary accepted %d; %s written%s",
		verdict, count(results, "probe."), count(results, "control."), accepted, seal.FileName, skippedNote)
	return detail, err
}

func count(results []seal.Result, prefix string) int {
	n := 0
	for _, x := range results {
		if strings.HasPrefix(x.Name, prefix) && x.OK {
			n++
		}
	}
	return n
}

func failures(results []seal.Result) string {
	var out []string
	for _, x := range results {
		if !x.OK && !x.Skipped {
			out = append(out, x.Name+": "+x.Detail)
		}
	}
	return strings.Join(out, " | ")
}

func Bites(results []seal.Result) bool {
	excusable := map[string]bool{}
	for _, name := range seal.SkippedControls(results) {
		if key := strings.TrimPrefix(name, "control."); key != seal.CanaryAttempt {
			excusable[key] = true
		}
	}
	red, excused := 0, 0
	for _, x := range results {
		key, ok := strings.CutPrefix(x.Name, "probe.")
		switch {
		case !ok:
		case !x.OK && !x.Inconclusive:
			red++
		case x.OK && excusable[key]:
			excused++
		}
	}
	return red > 0 && red+excused == 4
}

func (r *run) unsealCheck(ctx context.Context) (string, error) {
	f, err := r.env.Root.Create(unsealFile)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(unsealOverride)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	unsealed := r.env.Project
	unsealed.Name = r.meta.ID + "-unsealed"
	unsealed.Args = append(slices.Clone(r.env.Project.Args), "-f", r.env.Layout.Root+"/"+unsealFile)
	unsealed.Args[slices.Index(unsealed.Args, "-p")+1] = unsealed.Name
	results, accepted, err := hubstages.Probe(ctx, unsealed, r.base, r.env.ListenCanary, r.env.Strict)
	downErr := unsealed.Down(context.WithoutCancel(ctx))
	if err != nil {
		return "", err
	}
	detail := fmt.Sprintf("%s with default internal: false: probe %d/4 reached, canary accepted %d, project removed", unsealed.Name, 4-count(results, "probe."), accepted)
	if downErr != nil {
		return detail, downErr
	}
	if !Bites(results) {
		return detail, fmt.Errorf("the probes did not turn red without the seal: %s", failures(results))
	}
	return detail + "; the probes turn red", nil
}
