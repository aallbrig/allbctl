package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
)

// The exit-code contract of allbctl. It is documented in the root command's
// help and in README.md; keep all three in sync.
const (
	// exitOK: the command did what it was asked to.
	exitOK = 0
	// exitFailure: the command ran and failed, or a check did not pass.
	exitFailure = 1
	// exitUsage: the command line itself was wrong (unknown command, flag
	// or argument, or an invalid flag value). Nothing was attempted.
	exitUsage = 2
	// exitInterrupted: SIGINT or SIGTERM stopped the command (128 + SIGINT).
	exitInterrupted = 130
)

// errInterrupted is returned (wrapped) by a command that stopped early
// because its context was cancelled by a signal.
var errInterrupted = errors.New("interrupted")

// usageError marks an error as a mistake in how allbctl was invoked rather
// than a failure of the work it was asked to do: it exits with exitUsage and
// is followed by the command's usage.
type usageError struct {
	err error
}

func (e *usageError) Error() string { return e.err.Error() }

func (e *usageError) Unwrap() error { return e.err }

// usageErrorf returns a formatted usageError.
func usageErrorf(format string, args ...any) error {
	return &usageError{err: fmt.Errorf(format, args...)}
}

// asUsageError marks err as a usage error, unless it is nil or already one.
func asUsageError(err error) error {
	if err == nil || isUsageError(err) {
		return err
	}
	return &usageError{err: err}
}

func isUsageError(err error) bool {
	_, ok := errors.AsType[*usageError](err)
	return ok
}

// noArgs rejects positional arguments. Unlike cobra's default for a command
// with subcommands, a mistyped subcommand is an error rather than silently
// running the parent.
func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	if !cmd.HasAvailableSubCommands() {
		return usageErrorf("%q takes no arguments, got %q", cmd.CommandPath(), strings.Join(args, " "))
	}

	message := fmt.Sprintf("unknown command %q for %q", args[0], cmd.CommandPath())
	if cmd.SuggestionsMinimumDistance <= 0 {
		cmd.SuggestionsMinimumDistance = 2
	}
	if suggestions := cmd.SuggestionsFor(args[0]); len(suggestions) > 0 {
		message += "\n\nDid you mean this?\n\t" + strings.Join(suggestions, "\n\t")
	}
	return usageErrorf("%s", message)
}

// atMostOneArg accepts zero or one positional argument.
func atMostOneArg(cmd *cobra.Command, args []string) error {
	if len(args) > 1 {
		return usageErrorf("%q takes at most one argument, got %d: %q",
			cmd.CommandPath(), len(args), strings.Join(args, " "))
	}
	return nil
}

// Names of the commands cobra adds to a root command by itself.
const (
	helpCommandName       = "help"
	completionCommandName = "completion"
)

// prepareBuiltinCommands makes the `help` and `completion` commands follow
// the exit-code contract. cobra adds them only once a command is executed
// and leaves them lenient: `help <typo>` and `completion <typo>` exit 0, and
// a stray argument to a completion script is an ordinary failure. They are
// created here instead, ahead of time, and given argument validators like
// every other command. Calling it again changes nothing.
func prepareBuiltinCommands(root *cobra.Command) {
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()

	for _, cmd := range root.Commands() {
		switch cmd.Name() {
		case helpCommandName:
			cmd.Args = helpTopicExists
			cmd.Run = nil
			cmd.RunE = showHelpTopic
		case completionCommandName:
			// Runnable, so that its arguments are validated at all; on its
			// own it still shows its help.
			cmd.Args = noArgs
			cmd.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
			for _, shell := range cmd.Commands() {
				shell.Args = noArgs
			}
		}
	}
}

// helpTopic returns the command that `help <args>` asks about. It reports
// false when args do not name a command exactly.
func helpTopic(help *cobra.Command, args []string) (*cobra.Command, bool) {
	topic, rest, err := help.Root().Find(args)
	if err != nil || topic == nil || len(rest) > 0 {
		return nil, false
	}
	return topic, true
}

// helpTopicExists is the argument validator of `help`.
func helpTopicExists(help *cobra.Command, args []string) error {
	if _, ok := helpTopic(help, args); !ok {
		return usageErrorf("unknown help topic %q", strings.Join(args, " "))
	}
	return nil
}

// showHelpTopic prints the help of the command `help <args>` asks about:
// the same text as that command's --help.
func showHelpTopic(help *cobra.Command, args []string) error {
	topic, ok := helpTopic(help, args)
	if !ok {
		return helpTopicExists(help, args)
	}
	topic.InitDefaultHelpFlag()
	topic.InitDefaultVersionFlag()
	return topic.Help()
}

// classifyUsageErrors makes every flag-parsing and argument-validation error
// in root's command tree a usageError, whichever validator produced it.
func classifyUsageErrors(root *cobra.Command) {
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return asUsageError(err)
	})
	wrapArgsValidators(root)
}

func wrapArgsValidators(cmd *cobra.Command) {
	if validate := cmd.Args; validate != nil {
		cmd.Args = func(c *cobra.Command, args []string) error {
			return asUsageError(validate(c, args))
		}
	}
	for _, sub := range cmd.Commands() {
		wrapArgsValidators(sub)
	}
}

// exitCodeFor maps a command's outcome to the documented exit code.
// interrupted reports whether a signal cancelled the command's context; it
// wins over everything else because whatever the command returned, it did
// not get to finish.
func exitCodeFor(err error, interrupted bool) int {
	switch {
	case interrupted, errors.Is(err, errInterrupted):
		return exitInterrupted
	case err == nil:
		return exitOK
	case isUsageError(err):
		return exitUsage
	default:
		return exitFailure
	}
}

// reportError writes the one and only report of a failed command to stderr.
// Usage is shown for usage errors only: after a runtime failure it would
// bury the message that matters.
func reportError(stderr io.Writer, cmd *cobra.Command, err error, code int) {
	switch {
	case code == exitOK:
	case err == nil:
		// Interrupted, but the command wound down without an error of its own.
		writeLine(stderr, "Error: "+errInterrupted.Error())
	case code == exitUsage:
		writeLine(stderr, "Error: "+err.Error()+"\n\n"+strings.TrimRight(cmd.UsageString(), "\n"))
	default:
		writeLine(stderr, "Error: "+err.Error())
	}
}

// writeLine writes a diagnostic line. There is nowhere left to report a
// failure to write to stderr, so one is dropped.
func writeLine(w io.Writer, line string) {
	if _, err := fmt.Fprintln(w, line); err != nil {
		return
	}
}

// Execute runs the root command and exits with the documented exit code:
// 0 on success, 1 on failure, 2 on a usage error, 130 when interrupted.
func Execute() {
	os.Exit(run(rootCmd, os.Stderr))
}

// run executes root with a context that is cancelled by SIGINT or SIGTERM,
// so every command stops its external commands promptly, and returns the
// exit code. It returns rather than exits so deferred cleanup runs.
func run(root *cobra.Command, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// The first signal cancels the context. Handing the signal back to the
	// Go runtime right away means a second one terminates allbctl the hard
	// way if a command does not wind down.
	go func() {
		<-ctx.Done()
		stop()
	}()

	return executeCommand(ctx, root, stderr)
}

// executeCommand runs root and reports its outcome: the error (once, on
// stderr), telemetry (on success and on failure) and the exit code.
func executeCommand(ctx context.Context, root *cobra.Command, stderr io.Writer) int {
	// cobra must not print anything itself; reportError does it exactly once.
	root.SilenceErrors = true
	root.SilenceUsage = true
	prepareBuiltinCommands(root)
	classifyUsageErrors(root)

	cmd, err := root.ExecuteContextC(ctx)
	code := exitCodeFor(err, ctx.Err() != nil)

	finishTelemetry(ctx, err, code, stderr)
	reportError(stderr, cmd, err, code)
	return code
}
