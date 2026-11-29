package proc_test

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/aallbrig/allbctl/pkg/proc"
)

func TestObserveIsToldAboutEveryCommand(t *testing.T) {
	exe := helper(t, "echo")

	var mu sync.Mutex
	var seen []proc.Invocation
	restore := proc.Observe(func(invocation proc.Invocation) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, invocation)
	})

	if _, err := proc.Output(t.Context(), exe, "one"); err != nil {
		t.Fatalf("Output: %v", err)
	}
	if _, err := proc.CombinedOutput(t.Context(), exe, "two", "three"); err != nil {
		t.Fatalf("CombinedOutput: %v", err)
	}
	if _, err := proc.OutputEnv(t.Context(), []string{"ALLBCTL_KEEP=1"}, exe); err != nil {
		t.Fatalf("OutputEnv: %v", err)
	}
	if err := proc.Run(t.Context(), exe, "four"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	restore()
	if _, err := proc.Output(t.Context(), exe, "unobserved"); err != nil {
		t.Fatalf("Output after restore: %v", err)
	}

	want := [][]string{{exe, "one"}, {exe, "two", "three"}, {exe}, {exe, "four"}}
	if len(seen) != len(want) {
		t.Fatalf("observed %d commands, want %d: %v", len(seen), len(want), seen)
	}
	for i, argv := range want {
		if !slices.Equal(seen[i].Argv, argv) {
			t.Errorf("command %d: argv = %q, want %q", i, seen[i].Argv, argv)
		}
		if seen[i].Duration <= 0 {
			t.Errorf("command %d: duration = %v, want it measured", i, seen[i].Duration)
		}
	}
}

func TestObserveSeesFailedCommands(t *testing.T) {
	exe := helper(t, "fail")

	var calls atomic.Int32
	defer proc.Observe(func(proc.Invocation) { calls.Add(1) })()

	if _, err := proc.Output(t.Context(), exe); err == nil {
		t.Fatal("expected the helper to fail")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("observed %d commands, want 1", got)
	}
}
