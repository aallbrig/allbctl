package cmd

import (
	"bytes"
	"context"
	"runtime"
	"strings"
	"sync"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// Several sections of one `allbctl status` ask the same tool the same thing
// (`go version` is both a runtime and a package manager). Within one run the
// answer cannot change, so the sections share it: the run carries a memo of
// the commands it has run, keyed by their command line.

// runMemo remembers the output of the commands one run has executed.
type runMemo struct {
	mu    sync.Mutex
	calls map[string]*memoCall
	// slots bounds how many of the run's probes execute at the same time.
	// With nothing cached a run has some sixty tools to ask; started all at
	// once they compete for the processor with the few commands that take
	// seconds by themselves, and the run ends later than it has to.
	slots chan struct{}
}

// probeSlots is how many probes one run executes at the same time: one per
// processor, leaving some to the commands that are not probes.
func probeSlots() int {
	return max(runtime.NumCPU()-4, 4)
}

// memoCall is a command that is being, or has been, run.
type memoCall struct {
	once sync.Once
	out  []byte
	err  error
}

type runMemoKey struct{}

// withRunMemo returns a context under which probeOutput and
// probeCombinedOutput run every distinct command line only once. A context
// that already carries a memo is returned as it is.
func withRunMemo(ctx context.Context) context.Context {
	if _, ok := ctx.Value(runMemoKey{}).(*runMemo); ok {
		return ctx
	}
	return context.WithValue(ctx, runMemoKey{}, &runMemo{
		calls: make(map[string]*memoCall),
		slots: make(chan struct{}, probeSlots()),
	})
}

// Which of a command's streams a probe reads.
const (
	probeStdout   = "stdout"
	probeCombined = "combined"
)

// probeOutput is proc.Output for read-only questions: under withRunMemo the
// same command line is run once and every caller gets that answer.
func probeOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	return memoized(ctx, probeStdout, proc.Output, name, args)
}

// probeCombinedOutput is the proc.CombinedOutput counterpart of probeOutput.
func probeCombinedOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	return memoized(ctx, probeCombined, proc.CombinedOutput, name, args)
}

// probeOutputString is probeOutput with surrounding whitespace removed.
func probeOutputString(ctx context.Context, name string, args ...string) (string, error) {
	out, err := probeOutput(ctx, name, args...)
	return string(bytes.TrimSpace(out)), err
}

func memoized(
	ctx context.Context,
	stream string,
	run func(ctx context.Context, name string, args ...string) ([]byte, error),
	name string,
	args []string,
) ([]byte, error) {
	memo, ok := ctx.Value(runMemoKey{}).(*runMemo)
	if !ok {
		return run(ctx, name, args...)
	}

	key := stream + "\x00" + name + "\x00" + strings.Join(args, "\x00")
	memo.mu.Lock()
	call, found := memo.calls[key]
	if !found {
		call = &memoCall{}
		memo.calls[key] = call
	}
	memo.mu.Unlock()

	call.once.Do(func() {
		select {
		case memo.slots <- struct{}{}:
			defer func() { <-memo.slots }()
		case <-ctx.Done():
			call.err = context.Cause(ctx)
			return
		}
		call.out, call.err = run(ctx, name, args...)
	})
	// Every caller gets its own copy: one of them may modify it.
	return bytes.Clone(call.out), call.err
}
