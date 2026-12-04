package headless

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/d0lim/cockpit/internal/collect"
	"github.com/d0lim/cockpit/internal/collect/observer"
	"github.com/d0lim/cockpit/internal/compose"
	"github.com/d0lim/cockpit/internal/contract"
	"github.com/d0lim/cockpit/internal/hub/cli"
	"github.com/d0lim/cockpit/internal/hub/config"
	"github.com/d0lim/cockpit/internal/hub/pipeline"
	hubstages "github.com/d0lim/cockpit/internal/hub/stages"
	"github.com/d0lim/cockpit/internal/hub/store"
	"github.com/d0lim/cockpit/internal/mask"
	"github.com/d0lim/cockpit/internal/runnerbin"
	"github.com/d0lim/cockpit/internal/signal"
	"github.com/d0lim/cockpit/internal/version"
)

const (
	ExitInterrupted = 130
	logFile         = "run.log"
)

type Deps struct {
	Docker       compose.Docker
	EnsureImage  func(ctx context.Context) (runnerbin.Image, error)
	Home         string
	Out          io.Writer
	Free         func(port int) bool
	TempDir      string
	Now          func() time.Time
	Submitter    string
	ListenCanary hubstages.CanaryListener
	Limits       hubstages.Limits
}

type run struct {
	opts     Options
	deps     Deps
	st       *stages
	loaded   compose.Loaded
	base     int
	env      *hubstages.Env
	log      *os.File
	logger   *slog.Logger
	shared   atomic.Pointer[mask.Masker]
	stream   *signal.Stream
	observed *collect.Supervisor
	otlp     *observer.OTLP
	exited   time.Time
	meta     store.Meta
	lines    []string
	suiteRun *compose.RunnerResult
	booted   *contract.BootVerdict
	reasons  []string
	bundle   string
	claimed  bool
	broken   bool
	noCache  string
}

type check struct {
	name string
	fn   func() (string, error)
}

func (r *run) mask(s string) string { return r.env.Mask(s) }

func Run(ctx context.Context, opts Options, deps Deps) int {
	if deps.Free == nil {
		deps.Free = loopbackFree
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Limits == (hubstages.Limits{}) {
		deps.Limits = hubstages.DefaultLimits()
	}
	m, err := mask.New(mask.Options{Mode: mask.Hub})
	if err != nil {
		fmt.Fprintln(deps.Out, err)
		return cli.ExitRejected
	}
	r := &run{opts: opts, deps: deps, env: &hubstages.Env{
		Masker: m, RunnerUser: hubstages.HostRunnerUser(), Wire: opts.Wire, BuildCache: opts.BuildCache, Docker: deps.Docker, Limits: deps.Limits, Now: deps.Now, ListenCanary: deps.ListenCanary,
	}}
	r.share()
	r.st = &stages{out: deps.Out, mask: r.mask}
	r.meta = store.Meta{CockpitVersion: version.String(), Submitter: deps.Submitter, Keep: opts.Keep, Wire: opts.Wire, Declaration: opts.Declaration, CreatedAt: store.Timestamp(deps.Now())}
	refused := !r.prepare(ctx)
	if !refused {
		r.pipeline(ctx)
		r.deliver()
		r.cleanup(ctx)
	}
	r.release(ctx)
	if !refused {
		r.verdict()
	}
	switch {
	case ctx.Err() != nil:
		return ExitInterrupted
	case refused:
		return cli.ExitRejected
	case r.broken:
		return cli.ExitError
	}
	return cli.VerdictExit(string(r.meta.Verdict))
}

func (r *run) prepare(ctx context.Context) bool {
	git := compose.Git{Dir: r.opts.Project}
	checks := []check{{"outputs", r.outputs}, {"project", func() (string, error) {
		top, err := git.TopLevel(ctx)
		if err != nil {
			return "", err
		}
		if top != realOrSelf(r.opts.Project) {
			return "", fmt.Errorf("--project must be the top of a git worktree (%s)", top)
		}
		if r.meta.SHA, err = git.ResolveCommit(ctx, "HEAD"); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s at %s", top, r.meta.SHA[:12]), nil
	}}, {"declaration", func() (string, error) {
		loaded, err := compose.ReadDeclaration(ctx, git, r.meta.SHA, r.opts.Declaration)
		if err != nil {
			return "", err
		}
		r.loaded, r.meta.HostAPI = loaded, loaded.Declaration.HostAPI
		dirty, err := git.Dirty(ctx, loaded.Tree, relPaths(loaded.Declaration.Inputs.Dirty))
		if err != nil {
			return "", err
		}
		note := ""
		if len(dirty) > 0 {
			note = fmt.Sprintf("; warning: %d uncommitted changes, the run uses HEAD", len(dirty))
		}
		if r.opts.UnsealCheck && loaded.Declaration.NetworkLevel() == contract.NetworkOpen {
			return "", fmt.Errorf("--unseal-check needs network level sealed; this commit declares network: open")
		}
		if err := pipeline.WireRefusal(r.opts.Wire, r.meta.SHA, loaded.Declaration); err != nil {
			return "", err
		}
		suite, err := pickSuite(loaded, r.opts.Suite)
		r.meta.Suite = suite
		named := ""
		if r.opts.Declaration != "" {
			named = ", declaration " + r.opts.Declaration.Path()
		}
		return fmt.Sprintf("hostApi %d, suite %s%s%s", loaded.Declaration.HostAPI, suite, named, note), err
	}}, {"docker", func() (string, error) {
		if err := compose.CheckVersions(ctx, r.deps.Docker); err != nil {
			return "", err
		}
		img, err := r.deps.EnsureImage(ctx)
		r.meta.RunnerImage = &contract.RunnerImage{Tag: img.Tag, ID: img.ID}
		if err != nil {
			return "runner image " + img.Tag, err
		}
		return "runner image " + img.Tag + r.checkCacheExport(ctx), nil
	}}, {"run id", func() (string, error) {
		id, err := claimRunID(ctx, r.deps.Docker, r.meta.RunnerImage.Tag, r.deps.Now(), r.meta.SHA, claimTimeout)
		if id != "" {
			r.meta.ID, r.claimed = id, true
		}
		if err == nil {
			err = ctx.Err()
		}
		return fmt.Sprintf("run %s, held by container %s", id, claimName(id)), err
	}}, {"port block", func() (string, error) {
		cfg, err := config.Load(r.deps.Home)
		if err != nil {
			return "", err
		}
		r.env.Strict = cfg.Seal.Strict
		r.base, err = FreeBlock(cfg, r.deps.Free)
		slot := (r.base - cfg.Limits.PortBase) / compose.PortWidth
		r.meta.Slot = &slot
		return fmt.Sprintf("%d-%d, canary %d", r.base, r.base+compose.PortWidth-1, compose.CanaryPort(r.base)), err
	}}}
	for _, c := range checks {
		if r.st.run(c.name, c.fn) != nil {
			return false
		}
	}
	return true
}

func realOrSelf(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

func relPaths[T ~string](in []T) []string {
	out := make([]string, len(in))
	for i, p := range in {
		out[i] = string(p)
	}
	return out
}

func pickSuite(loaded compose.Loaded, want string) (string, error) {
	dir := string(loaded.Declaration.Scripts.Suites)
	var names []string
	for p, e := range loaded.Tree.Entries {
		if e.Type == "blob" && path.Dir(p) == dir && strings.HasSuffix(p, ".ts") {
			names = append(names, strings.TrimSuffix(path.Base(p), ".ts"))
		}
	}
	sort.Strings(names)
	switch {
	case want != "" && contains(names, want):
		return want, nil
	case want != "":
		return "", fmt.Errorf("suite %q is not in %s; the commit has %s", want, dir, strings.Join(names, ", "))
	case len(names) == 1:
		return names[0], nil
	}
	return "", fmt.Errorf("pass --suite; %s holds %d suites: %s", dir, len(names), strings.Join(names, ", "))
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
