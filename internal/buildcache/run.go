package buildcache

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/d0lim/cockpit/internal/mask"
)

const (
	lockFile = ".lock"
	lockPoll = 250 * time.Millisecond
)

type Drop struct {
	Service string
	File    string
	Reason  string
}

type Result struct {
	Services int
	Scanned  int
	Dropped  *Drop
}

func (r Result) String() string {
	counts := fmt.Sprintf("%d %s checked, %d new %s scanned", r.Services, plural(r.Services, "service"), r.Scanned, plural(r.Scanned, "file"))
	if r.Dropped != nil {
		return fmt.Sprintf("build cache dropped, the old one stays: %s %s (%s)", r.Dropped.File, r.Dropped.Reason, counts)
	}
	return "build cache gate passed: " + counts
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

func (d Dir) Run(ctx context.Context, build func(context.Context) error, find mask.Finder) (Result, error) {
	if err := os.MkdirAll(d.path, 0o700); err != nil {
		return Result{}, err
	}
	root, err := os.OpenRoot(d.path)
	if err != nil {
		return Result{}, err
	}
	defer root.Close()
	unlock, err := lock(ctx, root)
	if err != nil {
		return Result{}, err
	}
	defer unlock()
	if err := removeNext(root); err != nil {
		return Result{}, err
	}
	var res Result
	err = build(ctx)
	if err == nil {
		res = gate(ctx, root, find)
		err = ctx.Err()
	}
	return res, errors.Join(err, removeNext(root))
}

func lock(ctx context.Context, root *os.Root) (func(), error) {
	f, err := root.OpenFile(lockFile, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(lockPoll):
		}
	}
}

func removeNext(root *os.Root) error {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), nextSuffix) {
			errs = append(errs, root.RemoveAll(e.Name()))
		}
	}
	return errors.Join(errs...)
}
