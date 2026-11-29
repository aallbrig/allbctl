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
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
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
	defer observe(time.Now(), cmd)
	out, err := cmd.Output()
	return out, wrap(ctx, name, err)
}

// OutputEnv is Output with extra "KEY=value" variables added to the
// command's environment, overriding inherited ones of the same name.
func OutputEnv(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
	ctx, cancel := withDeadline(ctx)
	defer cancel()

	cmd := command(ctx, name, args...)
	// With duplicate keys the last entry wins.
	cmd.Env = append(cmd.Env, env...)
	defer observe(time.Now(), cmd)
	out, err := cmd.Output()
	return out, wrap(ctx, name, err)
}

// CombinedOutput runs the command and returns standard output and standard
// error interleaved. Standard input is empty.
func CombinedOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := withDeadline(ctx)
	defer cancel()

	cmd := command(ctx, name, args...)
	defer observe(time.Now(), cmd)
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

// Invocation describes one external command that was run.
type Invocation struct {
	// Argv is the command line: the program as it was named by the caller,
	// followed by its arguments.
	Argv []string
	// Duration is how long the command ran.
	Duration time.Duration
}

// observer is told about every command once it has finished.
var observer atomic.Pointer[func(Invocation)]

// Observe registers fn to be told about every command started through this
// package, after it finished, and returns a function that restores the
// previous observer. fn is called from whichever goroutine ran the command,
// so it must be safe for concurrent use. It exists so that the number of
// child processes a command spawns can be measured and kept in check.
func Observe(fn func(Invocation)) (restore func()) {
	previous := observer.Swap(&fn)
	return func() { observer.Store(previous) }
}

func observe(start time.Time, cmd *exec.Cmd) {
	fn := observer.Load()
	if fn == nil || cmd.Process == nil {
		// Not observed, or never started (the program was not found).
		return
	}
	(*fn)(Invocation{Argv: append([]string(nil), cmd.Args...), Duration: time.Since(start)})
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
	cmd.Env = Environ(os.Environ())
	return cmd
}

// repoBindingVars are the variables git exports to hooks (see
// `git rev-parse --local-env-vars`). They bind every git command in the
// process tree to one repository, overriding `-C <dir>` and the working
// directory.
var repoBindingVars = map[string]struct{}{
	"GIT_DIR": {}, "GIT_WORK_TREE": {}, "GIT_INDEX_FILE": {}, "GIT_COMMON_DIR": {},
	"GIT_OBJECT_DIRECTORY": {}, "GIT_ALTERNATE_OBJECT_DIRECTORIES": {},
	"GIT_NAMESPACE": {}, "GIT_PREFIX": {}, "GIT_IMPLICIT_WORK_TREE": {},
	"GIT_GRAFT_FILE": {}, "GIT_SHALLOW_FILE": {}, "GIT_NO_REPLACE_OBJECTS": {},
	"GIT_REPLACE_REF_BASE": {}, "GIT_INTERNAL_SUPER_PREFIX": {},
	"GIT_CONFIG": {}, "GIT_CONFIG_PARAMETERS": {}, "GIT_CONFIG_COUNT": {},
}

// Environ returns env without the variables that bind git to a specific
// repository.
//
// When allbctl (or its test suite) is started from a git hook it inherits
// GIT_DIR and friends. Left in place, every `git -C <other repo> ...` it
// runs would silently operate on the hook's repository instead: status
// would report the wrong repository, and `git init` would rewrite the
// hook repository's own config.
func Environ(env []string) []string {
	clean := make([]string, 0, len(env))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if _, bound := repoBindingVars[key]; bound {
			continue
		}
		clean = append(clean, entry)
	}
	return clean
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
