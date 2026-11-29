package osagnostic

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeHost stands in for the real machine: it never runs anything. Commands
// are recorded, and their results come from the results map keyed by the
// joined command line (or its first word).
type fakeHost struct {
	goos      string
	installed []string
	hostname  string
	results   map[string]fakeResult
	// uid is the effective user ID; the zero value is root.
	uid int

	// commands is every command line that was "run", in order.
	commands []string
	// deadlines records whether each command ran with a context deadline.
	deadlines []time.Duration
}

type fakeResult struct {
	output string
	err    error
}

func (f *fakeHost) host() host {
	return host{
		goos: f.goos,
		euid: func() int { return f.uid },
		lookPath: func(name string) bool {
			return slices.Contains(f.installed, name)
		},
		combinedOutput: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			line := strings.Join(append([]string{name}, args...), " ")
			f.commands = append(f.commands, line)

			remaining := time.Duration(0)
			if deadline, ok := ctx.Deadline(); ok {
				remaining = time.Until(deadline)
			}
			f.deadlines = append(f.deadlines, remaining)

			result, found := f.results[line]
			if !found {
				result = f.results[name]
			}
			return []byte(result.output), result.err
		},
		hostname: func() (string, error) {
			if f.hostname == "" {
				return "", errors.New("no hostname")
			}
			return f.hostname, nil
		},
	}
}

// errExit is what running a command that exits non-zero returns.
var errExit error = &exec.ExitError{}

func TestDefaultHostIsUsedForZeroValue(t *testing.T) {
	if got := (host{}).orDefault(); got.lookPath == nil || got.combinedOutput == nil || got.hostname == nil {
		t.Error("orDefault() on the zero value must return a fully wired host")
	}

	fake := (&fakeHost{goos: "plan9"}).host()
	if got := fake.orDefault(); got.goos != "plan9" {
		t.Errorf("orDefault() replaced a configured host (goos = %q)", got.goos)
	}
}

func TestHostRunAppliesTheTimeout(t *testing.T) {
	fake := &fakeHost{}

	if _, err := fake.host().run(t.Context(), time.Minute, "tool", "arg"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(fake.deadlines) != 1 || fake.deadlines[0] <= 0 || fake.deadlines[0] > time.Minute {
		t.Errorf("deadline = %v, want a deadline within one minute", fake.deadlines)
	}
	if got, want := fake.commands, []string{"tool arg"}; !slices.Equal(got, want) {
		t.Errorf("commands = %v, want %v", got, want)
	}
}
