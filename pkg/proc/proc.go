// Package proc runs external commands with a mandatory deadline.
//
// allbctl inspects the host by shelling out to dozens of tools (package
// managers, cloud CLIs, ssh-add, gpg, ...). Any one of them can block
// forever: waiting on a locked agent socket, a credential prompt, or a dead
// network. Every external command therefore goes through this package, which
// guarantees that a command is killed once its deadline passes and that it
// can never read from the terminal.
package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// DefaultTimeout bounds a command when the caller's context has no deadline.
const DefaultTimeout = 10 * time.Second

// waitDelay is how long to wait for a killed command's I/O to drain before
// abandoning it. Without it, a grandchild that inherited the output pipe can
// keep Wait blocked long after the direct child was killed.
const waitDelay = 2 * time.Second

// ErrTimeout is returned (wrapped) when a command is killed for exceeding
// its deadline.
var ErrTimeout = errors.New("command timed out")

// Exists reports whether name resolves to an executable on PATH.
func Exists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// Output runs the command and returns its standard output.
// Standard error is discarded and standard input is empty.
func Output(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := withDeadline(ctx)
	defer cancel()

	cmd := command(ctx, name, args...)
	out, err := cmd.Output()
	return out, wrap(ctx, name, err)
}

// CombinedOutput runs the command and returns standard output and standard
// error interleaved. Standard input is empty.
func CombinedOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := withDeadline(ctx)
	defer cancel()

	cmd := command(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	return out, wrap(ctx, name, err)
}

// Run runs the command, discarding its output.
func Run(ctx context.Context, name string, args ...string) error {
	_, err := Output(ctx, name, args...)
	return err
}

// OutputString runs the command and returns its standard output with
// surrounding whitespace removed.
func OutputString(ctx context.Context, name string, args ...string) (string, error) {
	out, err := Output(ctx, name, args...)
	return string(bytes.TrimSpace(out)), err
}

// withDeadline applies DefaultTimeout unless ctx already carries a deadline.
func withDeadline(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, DefaultTimeout)
}

func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	// Callers pass fixed tool names and argument lists; nothing here is
	// interpreted by a shell.
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // G204: argv is not shell-interpreted
	cmd.WaitDelay = waitDelay
	return cmd
}

func wrap(ctx context.Context, name string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%s: %w", name, ErrTimeout)
	}
	return err
}
