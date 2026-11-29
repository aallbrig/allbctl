package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

var errFakeCommand = errors.New("fake command failure")

func TestExitCodeFor(t *testing.T) {
	testCases := []struct {
		name        string
		err         error
		interrupted bool
		want        int
	}{
		{name: "success", want: exitOK},
		{name: "runtime failure", err: errFakeCommand, want: exitFailure},
		{name: "usage error", err: usageErrorf("bad flag"), want: exitUsage},
		{name: "wrapped usage error", err: fmt.Errorf("context: %w", usageErrorf("bad flag")), want: exitUsage},
		{name: "command reports an interrupt", err: fmt.Errorf("%w: stopped", errInterrupted), want: exitInterrupted},
		{name: "signal, command returned nothing", interrupted: true, want: exitInterrupted},
		{name: "signal wins over a failure", err: errFakeCommand, interrupted: true, want: exitInterrupted},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := exitCodeFor(tc.err, tc.interrupted); got != tc.want {
				t.Errorf("exitCodeFor(%v, %v) = %d, want %d", tc.err, tc.interrupted, got, tc.want)
			}
		})
	}
}

func TestNoArgs(t *testing.T) {
	leaf := &cobra.Command{Use: "leaf", Run: func(*cobra.Command, []string) {}}
	parent := &cobra.Command{Use: "parent"}
	parent.AddCommand(leaf, &cobra.Command{Use: "status", Run: func(*cobra.Command, []string) {}})

	if err := noArgs(leaf, nil); err != nil {
		t.Errorf("no arguments must be accepted, got %v", err)
	}

	err := noArgs(leaf, []string{"extra", "words"})
	if !isUsageError(err) || !strings.Contains(err.Error(), `takes no arguments, got "extra words"`) {
		t.Errorf("leaf command error = %v, want a usage error naming the extra arguments", err)
	}

	err = noArgs(parent, []string{"statsu"})
	if !isUsageError(err) {
		t.Fatalf("a mistyped subcommand must be a usage error, got %v", err)
	}
	for _, want := range []string{`unknown command "statsu" for "parent"`, "Did you mean this?", "status"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

func TestAtMostOneArg(t *testing.T) {
	cmd := &cobra.Command{Use: "db"}
	for _, args := range [][]string{nil, {"one"}} {
		if err := atMostOneArg(cmd, args); err != nil {
			t.Errorf("atMostOneArg(%v) = %v, want nil", args, err)
		}
	}
	if err := atMostOneArg(cmd, []string{"one", "two"}); !isUsageError(err) {
		t.Errorf("two arguments must be a usage error, got %v", err)
	}
}

// telemetrySpy replaces the telemetry seams for one test and records what
// executeCommand did with them.
type telemetrySpy struct {
	spans       *tracetest.SpanRecorder
	shutdowns   int
	shutdownErr error
	// metrics holds the success flag of every recorded command metric.
	metrics []bool
}

func installTelemetrySpy(t *testing.T) *telemetrySpy {
	t.Helper()

	spy := &telemetrySpy{spans: tracetest.NewSpanRecorder()}
	previousProvider := otel.GetTracerProvider()
	previousSetup, previousRecord := telemetrySetup, recordCommandMetrics
	t.Cleanup(func() {
		otel.SetTracerProvider(previousProvider)
		telemetrySetup, recordCommandMetrics = previousSetup, previousRecord
		activeTelemetry = nil
	})

	telemetrySetup = func(context.Context, bool) (func(context.Context) error, error) {
		otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spy.spans)))
		return func(context.Context) error {
			spy.shutdowns++
			return spy.shutdownErr
		}, nil
	}
	recordCommandMetrics = func(_ context.Context, _ string, _ time.Duration, success bool) {
		spy.metrics = append(spy.metrics, success)
	}
	return spy
}

// fakeRoot is a root command wired like the real one, with a single "work"
// subcommand that does whatever the test needs.
func fakeRoot(work func(cmd *cobra.Command) error, args ...string) *cobra.Command {
	root := &cobra.Command{
		Use: "fake",
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			initTelemetry(cmd, args)
			return nil
		},
	}
	sub := &cobra.Command{
		Use:  "work",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return work(cmd) },
	}
	sub.Flags().Int("limit", 0, "a flag to get wrong")
	root.AddCommand(sub)
	root.SetArgs(args)
	root.SetOut(&bytes.Buffer{})
	return root
}

func TestExecuteCommand_Success(t *testing.T) {
	spy := installTelemetrySpy(t)
	var stderr bytes.Buffer

	code := executeCommand(t.Context(), fakeRoot(func(*cobra.Command) error { return nil }, "work"), &stderr)

	if code != exitOK {
		t.Errorf("exit code = %d, want %d", code, exitOK)
	}
	if stderr.Len() != 0 {
		t.Errorf("a successful command wrote to stderr: %q", stderr.String())
	}
	if len(spy.metrics) != 1 || !spy.metrics[0] {
		t.Errorf("metrics = %v, want one record with success=true", spy.metrics)
	}
	if spy.shutdowns != 1 {
		t.Errorf("telemetry was shut down %d time(s), want 1", spy.shutdowns)
	}
}

// TestExecuteCommand_FailureIsRecordedAndFlushed is the regression test for
// failed commands never reaching telemetry: metrics hard-coded success=true
// and lived in a post-run hook that cobra skips when RunE fails.
func TestExecuteCommand_FailureIsRecordedAndFlushed(t *testing.T) {
	spy := installTelemetrySpy(t)
	var stderr bytes.Buffer

	code := executeCommand(t.Context(), fakeRoot(func(*cobra.Command) error { return errFakeCommand }, "work"), &stderr)

	if code != exitFailure {
		t.Errorf("exit code = %d, want %d", code, exitFailure)
	}
	if len(spy.metrics) != 1 || spy.metrics[0] {
		t.Errorf("metrics = %v, want one record with success=false", spy.metrics)
	}
	if spy.shutdowns != 1 {
		t.Errorf("telemetry was shut down %d time(s), want 1: a failed command must still flush", spy.shutdowns)
	}

	ended := spy.spans.Ended()
	if len(ended) != 1 {
		t.Fatalf("%d span(s) ended, want the command's root span", len(ended))
	}
	if got := ended[0].Status().Code; got != codes.Error {
		t.Errorf("span status = %v, want Error", got)
	}
	if len(ended[0].Events()) == 0 {
		t.Error("the command's error was not recorded on its span")
	}

	if got, want := stderr.String(), "Error: fake command failure\n"; got != want {
		t.Errorf("stderr = %q, want exactly %q (the error once, no usage)", got, want)
	}
}

func TestExecuteCommand_UsageErrors(t *testing.T) {
	testCases := []struct {
		name        string
		args        []string
		wantMessage string
	}{
		{name: "unexpected argument", args: []string{"work", "extra"}, wantMessage: "unknown command"},
		{name: "unknown flag", args: []string{"work", "--nope"}, wantMessage: "unknown flag: --nope"},
		{name: "invalid flag value", args: []string{"work", "--limit", "many"}, wantMessage: "invalid argument"},
		// cobra adds `help` and `completion` itself; they follow the same contract.
		{name: "help for an unknown command", args: []string{"help", "nosuch"}, wantMessage: `unknown help topic "nosuch"`},
		{name: "help with a stray argument", args: []string{"help", "work", "extra"}, wantMessage: `unknown help topic "work extra"`},
		{name: "help with an unknown flag", args: []string{"help", "--nope"}, wantMessage: "unknown flag: --nope"},
		{
			name: "completion for an unknown shell", args: []string{"completion", "nosuchshell"},
			wantMessage: `unknown command "nosuchshell" for "fake completion"`,
		},
		{
			name: "completion with a stray argument", args: []string{"completion", "bash", "extra"},
			wantMessage: `"fake completion bash" takes no arguments, got "extra"`,
		},
		{name: "completion with an unknown flag", args: []string{"completion", "zsh", "--nope"}, wantMessage: "unknown flag: --nope"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			spy := installTelemetrySpy(t)
			ran := false
			root := fakeRoot(func(*cobra.Command) error {
				ran = true
				return nil
			}, tc.args...)
			var stderr bytes.Buffer

			code := executeCommand(t.Context(), root, &stderr)

			if code != exitUsage {
				t.Errorf("exit code = %d, want %d", code, exitUsage)
			}
			if ran {
				t.Error("the command ran despite the usage error")
			}
			if n := strings.Count(stderr.String(), tc.wantMessage); n != 1 {
				t.Errorf("%q appears %d time(s) on stderr, want exactly once:\n%s", tc.wantMessage, n, stderr.String())
			}
			if !strings.Contains(stderr.String(), "Usage:") {
				t.Errorf("a usage error must show the usage:\n%s", stderr.String())
			}
			if len(spy.metrics) != 0 {
				t.Errorf("metrics = %v: a command that never started must not be recorded", spy.metrics)
			}
		})
	}
}

func TestExecuteCommand_BuiltinCommandsStillWork(t *testing.T) {
	testCases := []struct {
		name string
		args []string
		want string
	}{
		{name: "help", args: []string{"help"}, want: "Available Commands:"},
		{name: "help for a command", args: []string{"help", "work"}, want: "fake work [flags]"},
		{name: "help for a nested builtin", args: []string{"help", "completion", "bash"}, want: "fake completion bash"},
		{name: "completion alone lists the shells", args: []string{"completion"}, want: "powershell"},
		{name: "completion script", args: []string{"completion", "bash"}, want: "bash completion"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			installTelemetrySpy(t)
			root := fakeRoot(func(*cobra.Command) error { return nil }, tc.args...)
			var stdout, stderr bytes.Buffer
			root.SetOut(&stdout)

			if code := executeCommand(t.Context(), root, &stderr); code != exitOK {
				t.Fatalf("exit code = %d, want %d\nstderr:\n%s", code, exitOK, stderr.String())
			}
			if !strings.Contains(stdout.String(), tc.want) {
				t.Errorf("stdout does not contain %q:\n%s", tc.want, stdout.String())
			}
			if stderr.Len() != 0 {
				t.Errorf("a successful command wrote to stderr: %q", stderr.String())
			}
		})
	}
}

func TestExecuteCommand_UsageErrorFromTheCommandItself(t *testing.T) {
	installTelemetrySpy(t)
	var stderr bytes.Buffer
	root := fakeRoot(func(*cobra.Command) error { return usageErrorf("invalid --limit -1") }, "work")

	code := executeCommand(t.Context(), root, &stderr)

	if code != exitUsage {
		t.Errorf("exit code = %d, want %d", code, exitUsage)
	}
	if !strings.HasPrefix(stderr.String(), "Error: invalid --limit -1\n") || !strings.Contains(stderr.String(), "Usage:") {
		t.Errorf("stderr = %q, want the error followed by the usage", stderr.String())
	}
}

func TestExecuteCommand_Interrupted(t *testing.T) {
	spy := installTelemetrySpy(t)
	ctx, cancel := context.WithCancel(t.Context())
	var stderr bytes.Buffer
	// The command sees its context cancelled (as a signal does) and winds
	// down without an error of its own.
	root := fakeRoot(func(cmd *cobra.Command) error {
		cancel()
		<-cmd.Context().Done()
		return nil
	}, "work")

	code := executeCommand(ctx, root, &stderr)

	if code != exitInterrupted {
		t.Errorf("exit code = %d, want %d", code, exitInterrupted)
	}
	if got, want := stderr.String(), "Error: interrupted\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
	if len(spy.metrics) != 1 || spy.metrics[0] {
		t.Errorf("metrics = %v, want one record with success=false", spy.metrics)
	}
	if spy.shutdowns != 1 {
		t.Errorf("telemetry was shut down %d time(s), want 1", spy.shutdowns)
	}
}

func TestExecuteCommand_TelemetryShutdownFailureIsOnlyAWarning(t *testing.T) {
	spy := installTelemetrySpy(t)
	spy.shutdownErr = errors.New("collector unreachable")
	var stderr bytes.Buffer

	code := executeCommand(t.Context(), fakeRoot(func(*cobra.Command) error { return nil }, "work"), &stderr)

	if code != exitOK {
		t.Errorf("exit code = %d, want %d: telemetry must not fail a command that succeeded", code, exitOK)
	}
	if !strings.Contains(stderr.String(), "telemetry shutdown warning: collector unreachable") {
		t.Errorf("stderr = %q, want a telemetry warning", stderr.String())
	}
}
