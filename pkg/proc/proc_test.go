package proc_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// The tests re-execute the test binary as a helper process so they behave
// identically on Linux, macOS and Windows without depending on host tools.
const helperEnv = "ALLBCTL_PROC_HELPER"

func TestMain(m *testing.M) {
	switch os.Getenv(helperEnv) {
	case "echo":
		fmt.Print("  out\n")
		fmt.Fprintln(os.Stderr, "err")
		os.Exit(0)
	case "fail":
		fmt.Fprintln(os.Stderr, "boom")
		os.Exit(3)
	case "sleep":
		time.Sleep(time.Minute)
		os.Exit(0)
	case "env":
		fmt.Print(os.Getenv("GIT_DIR") + "|" + os.Getenv("GIT_INDEX_FILE") + "|" + os.Getenv("ALLBCTL_KEEP"))
		os.Exit(0)
	case "stdin":
		buf := make([]byte, 1)
		if n, err := os.Stdin.Read(buf); n == 0 && errors.Is(err, io.EOF) {
			fmt.Print("eof")
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func helper(t *testing.T, mode string) string {
	t.Helper()
	t.Setenv(helperEnv, mode)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return exe
}

func TestOutputReturnsStdoutOnly(t *testing.T) {
	out, err := proc.Output(t.Context(), helper(t, "echo"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := string(out); got != "  out\n" {
		t.Errorf("Output = %q, want only stdout", got)
	}
}

func TestOutputStringTrims(t *testing.T) {
	got, err := proc.OutputString(t.Context(), helper(t, "echo"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "out" {
		t.Errorf("OutputString = %q, want %q", got, "out")
	}
}

func TestCombinedOutputIncludesStderr(t *testing.T) {
	out, err := proc.CombinedOutput(t.Context(), helper(t, "echo"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := string(out); !strings.Contains(got, "out") || !strings.Contains(got, "err") {
		t.Errorf("CombinedOutput = %q, want stdout and stderr", got)
	}
}

func TestNonZeroExitIsAnExitError(t *testing.T) {
	err := proc.Run(t.Context(), helper(t, "fail"))
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("error = %v, want *exec.ExitError", err)
	}
	if exitErr.ExitCode() != 3 {
		t.Errorf("exit code = %d, want 3", exitErr.ExitCode())
	}
	if errors.Is(err, proc.ErrTimeout) {
		t.Error("a plain failure must not be reported as a timeout")
	}
}

func TestCommandIsKilledAtDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := proc.Output(ctx, helper(t, "sleep"))
	elapsed := time.Since(start)

	if !errors.Is(err, proc.ErrTimeout) {
		t.Fatalf("error = %v, want ErrTimeout", err)
	}
	if elapsed > 10*time.Second {
		t.Errorf("command ran for %s; it should be killed at its deadline", elapsed)
	}
}

func TestStdinIsEmpty(t *testing.T) {
	// A command that prompts must see EOF immediately rather than block on
	// the user's terminal.
	out, err := proc.Output(t.Context(), helper(t, "stdin"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(out) != "eof" {
		t.Errorf("helper read from stdin (%q); stdin must be empty", out)
	}
}

func TestOutputEnvAddsAndOverridesVariables(t *testing.T) {
	exe := helper(t, "env")
	t.Setenv("ALLBCTL_KEEP", "inherited")

	out, err := proc.OutputEnv(t.Context(), []string{"ALLBCTL_KEEP=overridden"}, exe)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := string(out); got != "||overridden" {
		t.Errorf("helper saw %q, want the overriding value", got)
	}

	// Without an override the inherited environment is passed on.
	out, err = proc.OutputEnv(t.Context(), nil, exe)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := string(out); got != "||inherited" {
		t.Errorf("helper saw %q, want the inherited value", got)
	}
}

func TestMissingCommand(t *testing.T) {
	const name = "allbctl-definitely-not-a-real-command"
	if proc.Exists(name) {
		t.Fatalf("Exists(%q) = true", name)
	}
	if err := proc.Run(t.Context(), name); err == nil {
		t.Error("running a missing command should fail")
	}
}

func TestExistsFindsGo(t *testing.T) {
	if !proc.Exists("go") {
		t.Error(`Exists("go") = false; the Go toolchain is on PATH while tests run`)
	}
}

func TestRepositoryBindingGitVarsAreNotInherited(t *testing.T) {
	// A git hook exports these; a child git must not be bound to the hook's
	// repository.
	t.Setenv("GIT_DIR", "/somewhere/.git")
	t.Setenv("GIT_INDEX_FILE", "/somewhere/.git/index")
	t.Setenv("ALLBCTL_KEEP", "kept")

	out, err := proc.Output(t.Context(), helper(t, "env"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := string(out); got != "||kept" {
		t.Errorf("child saw %q, want GIT_DIR and GIT_INDEX_FILE removed and other variables kept", got)
	}
}

func TestEnvironKeepsUnrelatedGitVars(t *testing.T) {
	got := proc.Environ([]string{"GIT_DIR=/x", "GIT_AUTHOR_NAME=Test", "PATH=/bin", "GIT_WORK_TREE=/y", "MALFORMED"})
	want := []string{"GIT_AUTHOR_NAME=Test", "PATH=/bin", "MALFORMED"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("Environ = %v, want %v", got, want)
	}
}
