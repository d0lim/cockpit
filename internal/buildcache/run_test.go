package buildcache

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/d0lim/cockpit/internal/ports/porttest"
)

var runMutations = []porttest.Mutation{
	{"two runs on one directory build one after the other", "return before the flock in lock", "red: the second build starts while the first holds the directory", "TestTwoRunsOnOneDirectoryBuildOneAfterTheOther"},
	{"a run waiting for the directory stops when its context ends", "wait on time.After alone in lock", "red: the cancelled run still waits after its context ended", "TestARunWaitingForTheDirectoryStopsWhenItsContextEnds"},
	{"an interrupt stops the gate's reads", "read the file itself instead of ctxReader in gatekeeper.scan and gatekeeper.reused", "red: the interrupted run swaps in the new cache", "TestAnInterruptAfterTheBuildDropsTheNewCacheAndReturnsTheInterruption"},
	{"an interrupt during the gate ends the run with the interruption", "drop err = ctx.Err() after gate in Dir.Run", "red: the interrupted run returns no error", "TestAnInterruptAfterTheBuildDropsTheNewCacheAndReturnsTheInterruption"},
}

func TestRunMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "run_test.go", runMutations)
}

func holding(t *testing.T, d Dir) (release func(), done <-chan error) {
	t.Helper()
	entered, leave, finished := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		_, err := d.Run(context.Background(), func(context.Context) error {
			close(entered)
			<-leave
			return nil
		}, finder(t))
		finished <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("canary: the first run never started its build")
	}
	return func() { close(leave) }, finished
}

func TestTwoRunsOnOneDirectoryBuildOneAfterTheOther(t *testing.T) {
	d := newCache(t, nil)
	release, first := holding(t, d)
	second := make(chan struct{})
	go func() {
		_, _ = d.Run(context.Background(), func(context.Context) error {
			close(second)
			return nil
		}, finder(t))
	}()
	select {
	case <-second:
		t.Fatal("the second build started while the first held the directory")
	case <-time.After(3 * lockPoll):
	}
	release()
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	select {
	case <-second:
	case <-time.After(5 * time.Second):
		t.Fatal("canary: the second build never started after the first ended")
	}
	if info, err := os.Stat(filepath.Join(d.Path(), lockFile)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("lock file %v: %v", info, err)
	}
}

func TestARunWaitingForTheDirectoryStopsWhenItsContextEnds(t *testing.T) {
	d := newCache(t, nil)
	release, first := holding(t, d)
	defer func() {
		release()
		<-first
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*lockPoll)
	defer cancel()
	var built atomic.Bool
	returned := make(chan error, 1)
	go func() {
		_, err := d.Run(ctx, func(context.Context) error {
			built.Store(true)
			return nil
		}, finder(t))
		returned <- err
	}()
	select {
	case err := <-returned:
		if !errors.Is(err, context.DeadlineExceeded) || built.Load() {
			t.Fatalf("the waiting run returned %v, built %v", err, built.Load())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the cancelled run still waits after its context ended")
	}
}

func TestAnInterruptAfterTheBuildDropsTheNewCacheAndReturnsTheInterruption(t *testing.T) {
	d := newCache(t, oldApp)
	clean := tree{"app.next/blobs/sha256/new1": gz(t, "clean"), "app.next/index.json": []byte(`{"new":true}`)}
	if res, err := d.Run(context.Background(), exports(t, d, clean), finder(t)); err != nil || res.Dropped != nil {
		t.Fatalf("canary: a clean run without an interrupt is dropped: %+v %v", res, err)
	}
	d = newCache(t, oldApp)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res, err := d.Run(ctx, func(c context.Context) error {
		write(t, d.Path(), clean)
		cancel()
		return nil
	}, finder(t))
	if !errors.Is(err, context.Canceled) || res.Dropped == nil {
		t.Fatalf("the interrupted run returned %+v %v", res, err)
	}
	if read(t, d, "app/index.json") != `{"old":true}` || len(nexts(t, d)) != 0 {
		t.Fatalf("the interrupted run changed the old cache or left a next directory")
	}
}
