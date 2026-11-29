package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"github.com/spf13/cobra"

	"github.com/mitchellh/go-homedir"
	"github.com/spf13/viper"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// tracerName is the OpenTelemetry instrumentation scope for every span
// allbctl starts.
const tracerName = "github.com/aallbrig/allbctl"

// telemetryShutdownTimeout bounds flushing the telemetry providers on exit.
const telemetryShutdownTimeout = 5 * time.Second

var cfgFile string
var debugMode bool

// commandTelemetry is the telemetry of the command invocation in progress.
type commandTelemetry struct {
	// span is the root span of the invocation.
	span        trace.Span
	commandPath string
	start       time.Time
	shutdown    func(context.Context) error
}

// activeTelemetry is set by initTelemetry and consumed by finishTelemetry.
// It is nil when no command got far enough to start telemetry (help,
// --version, usage errors).
var activeTelemetry *commandTelemetry

// Seams for tests, which must not install real exporters.
var (
	telemetrySetup       = telemetry.Setup
	recordCommandMetrics = telemetry.RecordCommandMetrics
)

var rootCmd = &cobra.Command{
	Use:   "allbctl",
	Short: "allbctl (aka allbrightctl) is a CLI for Andrew Allbright specific tasks",
	Long: `allbctl (aka allbrightctl) is a CLI for Andrew Allbright specific tasks.

Example commands for allbctl:

$ allbctl bootstrap status
$ allbctl bootstrap install
$ allbctl status
$ allbctl status runtimes              # Show detected programming runtimes
$ allbctl status projects              # Show git repositories in ~/src
$ allbctl status list-packages         # Show package counts from all package managers
$ allbctl status db                    # Show detected databases and their status
$ allbctl status network               # Show network interface information
$ allbctl status containers            # Show container/virtualization info
$ allbctl status security              # Show SSH keys, GPG keys, and keyring
$ allbctl status systemctl             # Show systemd service counts
$ allbctl status git                   # Show git global configuration
$ allbctl status ports                 # Show listening ports
$ allbctl status cloud-native          # Show cloud CLI versions and profiles
$ allbctl status cloud-native aws      # Show detailed AWS resources by region
$ allbctl update                       # Update all detected package managers
$ allbctl update --dry-run             # Preview updates without executing
$ allbctl update --managers apt,npm    # Only update apt and npm
$ allbctl status ports --output json   # Machine-readable output (every status command, version, bootstrap status)
$ allbctl schema StatusPorts           # JSON Schema of that output

Exit codes:

  0    Success.
  1    The command ran and failed, or a check did not pass: a package
       manager failed to update, a bootstrap step failed, or
       "bootstrap status" found the machine not fully configured.
  2    Usage error: unknown command, flag or argument, or an invalid flag
       value. Nothing was attempted.
  130  Interrupted by SIGINT (Ctrl-C) or SIGTERM.

Command output is written to stdout. Errors and diagnostics are written to
stderr, and an error is reported exactly once.

With --output json, a command prints exactly one JSON document to stdout;
errors still go to stderr and the exit codes are the same. "allbctl schema"
prints the JSON Schema of every document.
`,
	Version:           Version,
	Args:              noArgs,
	SilenceErrors:     true,
	SilenceUsage:      true,
	PersistentPreRunE: preRun,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return cmd.Help()
	},
}

// commandContext returns the context a command was executed with, or a
// background context for a command invoked without one (as tests do).
func commandContext(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

func init() {
	rootCmd.AddCommand(BootstrapCmd)
	rootCmd.AddCommand(StatusCmd)
	rootCmd.AddCommand(UpdateCmd)

	// Add subcommands to status
	StatusCmd.AddCommand(RuntimesCmd)
	StatusCmd.AddCommand(ListPackagesCmd)
	StatusCmd.AddCommand(ProjectsCmd)
	StatusCmd.AddCommand(DbCmd)
	StatusCmd.AddCommand(NetworkCmd)
	StatusCmd.AddCommand(ContainersCmd)
	StatusCmd.AddCommand(SecurityCmd)
	StatusCmd.AddCommand(SystemctlCmd)
	StatusCmd.AddCommand(GitConfigCmd)
	StatusCmd.AddCommand(PortsCmd)
	StatusCmd.AddCommand(CloudNativeCmd)

	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.allbctl.yaml)")
	rootCmd.PersistentFlags().BoolVar(&debugMode, "debug", false, "Enable debug telemetry (structured logs, traces, and metrics to stderr)")

	rootCmd.SetVersionTemplate(fmt.Sprintf("allbctl %s (commit %s)\n", Version, Commit))
}

// preRun runs before every command: it loads the config file, then starts
// telemetry. finishTelemetry (called by executeCommand) is its counterpart.
func preRun(cmd *cobra.Command, args []string) error {
	if err := initConfig(cmd.ErrOrStderr()); err != nil {
		return err
	}
	initTelemetry(cmd, args)
	return nil
}

// initTelemetry sets up the OTel providers and starts a root span for the
// command invocation. A setup failure is a warning, never a command failure.
func initTelemetry(cmd *cobra.Command, args []string) {
	ctx := commandContext(cmd)

	shutdown, err := telemetrySetup(ctx, debugMode)
	if err != nil {
		writeLine(cmd.ErrOrStderr(), fmt.Sprintf("telemetry setup warning: %v", err))
		return
	}

	// Start a root span that covers the entire command execution.
	// The span is stored in ctx and ended in finishTelemetry.
	ctx, span := otel.Tracer(tracerName).Start(
		ctx, cmd.CommandPath(),
		trace.WithAttributes(
			attribute.String("command", cmd.CommandPath()),
			attribute.StringSlice("args", args),
			attribute.String("version", Version),
		),
	)
	cmd.SetContext(ctx)

	activeTelemetry = &commandTelemetry{
		span:        span,
		commandPath: cmd.CommandPath(),
		start:       time.Now(),
		shutdown:    shutdown,
	}

	telemetry.Logger.InfoContext(ctx, "command.start",
		"command", cmd.CommandPath(),
		"args", args,
		"debug", debugMode,
		"version", Version,
	)
}

// finishTelemetry ends the command span, records metrics with the command's
// real outcome and flushes the providers. executeCommand calls it whether
// the command succeeded, failed or was interrupted; cobra's post-run hooks
// cannot do this job because they are skipped when a command fails.
func finishTelemetry(ctx context.Context, err error, exitCode int, stderr io.Writer) {
	active := activeTelemetry
	if active == nil {
		return
	}
	activeTelemetry = nil

	// The command's context is cancelled after an interrupt; the outcome
	// must still be recorded.
	span := active.span
	ctx = trace.ContextWithSpan(context.WithoutCancel(ctx), span)
	duration := time.Since(active.start)
	success := exitCode == exitOK

	span.SetAttributes(
		attribute.Int64("duration_ms", duration.Milliseconds()),
		attribute.Int("exit_code", exitCode),
	)
	switch {
	case err != nil:
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	case !success:
		span.SetStatus(codes.Error, errInterrupted.Error())
	default:
		span.SetStatus(codes.Ok, "")
	}
	span.End()

	telemetry.Logger.InfoContext(ctx, "command.finish",
		"command", active.commandPath,
		"duration_ms", duration.Milliseconds(),
		"success", success,
		"exit_code", exitCode,
	)

	recordCommandMetrics(ctx, active.commandPath, duration, success)

	shutdownCtx, cancel := context.WithTimeout(ctx, telemetryShutdownTimeout)
	defer cancel()
	if shutdownErr := active.shutdown(shutdownCtx); shutdownErr != nil {
		// A telemetry problem must not change the command's exit code.
		writeLine(stderr, fmt.Sprintf("telemetry shutdown warning: %v", shutdownErr))
	}
}

// initConfig loads the config file: the one named by --config, or
// ~/.allbctl.{yaml,json,...} when there is one. A config file that was asked
// for but cannot be used is an error rather than silently ignored.
func initConfig(stderr io.Writer) error {
	if cfgFile != "" {
		viper.SetConfigFile(cfgFile)
	} else if home, err := homedir.Dir(); err == nil {
		// Without a home directory there is no default config file to
		// look for, and ReadInConfig reports it as not found.
		viper.AddConfigPath(home)
		viper.SetConfigName(".allbctl")
	}

	viper.AutomaticEnv()

	err := viper.ReadInConfig()
	_, notFound := errors.AsType[viper.ConfigFileNotFoundError](err)
	switch {
	case err == nil:
		// Diagnostics go to stderr so they never end up in piped command output.
		writeLine(stderr, "Using config file: "+viper.ConfigFileUsed())
		return nil
	case cfgFile == "" && notFound:
		return nil
	case cfgFile != "" && errors.Is(err, fs.ErrNotExist):
		return usageErrorf("invalid --config: %w", err)
	default:
		return fmt.Errorf("reading config file %s: %w", viper.ConfigFileUsed(), err)
	}
}
