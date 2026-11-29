package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/spf13/cobra"

	"github.com/aallbrig/allbctl/pkg/telemetry"
)

const (
	subcommandUpdate  = "update"
	subcommandUpgrade = "upgrade"

	// updateInterruptGrace is how long an interrupted package manager gets
	// to release its locks and exit before it is killed.
	updateInterruptGrace = 10 * time.Second
)

var (
	updateDryRun   bool
	updateManagers []string
)

// packageManagerUpdate defines how to update a specific package manager
type packageManagerUpdate struct {
	Name        string     // e.g., "apt", "brew"
	NeedsSudo   bool       // whether commands need sudo prefix
	Commands    [][]string // each inner slice is one command to run
	Description string     // human-readable description
}

// UpdateCmd represents the update command
var UpdateCmd = &cobra.Command{
	Use:   subcommandUpdate,
	Short: "Update and upgrade all detected package managers",
	Long: `Update and upgrade packages from all detected package managers on the system.

Runs update/upgrade commands for each detected package manager sequentially.
Some managers require sudo and will prompt for your password.

Supported managers: apt, flatpak, snap, dnf, yum, pacman, brew, choco, winget, npm, pipx, gem

Intentionally skipped:
  pip   - Risky to auto-upgrade all pip packages (can break system Python)
  cargo - No global upgrade mechanism
  go    - No global upgrade mechanism

Use --dry-run to preview what commands would be executed.
Use --managers to limit which package managers are updated.

A package manager that fails does not stop the others: every selected manager
is attempted, a summary of which succeeded, failed and were skipped is
printed, and the exit code is 1 when any of them failed.

--managers accepts only the supported managers listed above; any other name
is a usage error (exit code 2). A supported manager that is not installed on
this system is skipped, which is not a failure. --dry-run executes nothing
and so never fails because an update would.

Ctrl-C interrupts the package manager that is running, skips the ones still
queued and exits with code 130.

Examples:
  allbctl update                    # Update everything detected
  allbctl update --dry-run          # Preview what would happen
  allbctl update --managers apt,npm # Only update apt and npm`,
	Aliases: []string{"up", subcommandUpgrade},
	Args:    noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		requested := normalizeManagerNames(updateManagers)
		if cmd.Flags().Changed("managers") && len(requested) == 0 {
			return usageErrorf("--managers needs at least one package manager name")
		}
		if err := validateRequestedManagers(getUpdatableManagers(), requested); err != nil {
			return err
		}

		// The root context is cancelled by Ctrl-C too, but only for the
		// first one. Holding SIGINT here for as long as the update runs
		// keeps a second Ctrl-C from killing allbctl while a package
		// manager is still releasing its locks.
		ctx, stop := signal.NotifyContext(commandContext(cmd), os.Interrupt)
		defer stop()
		return newUpdateRun(updateDryRun, requested).run(ctx)
	},
}

func init() {
	UpdateCmd.Flags().BoolVar(&updateDryRun, "dry-run", false, "Preview update commands without executing them")
	UpdateCmd.Flags().StringSliceVar(&updateManagers, "managers", nil,
		"Comma-separated list of package managers to update (default: all detected)")
}

// getUpdatableManagers returns the registry of all supported package manager update definitions
func getUpdatableManagers() []packageManagerUpdate {
	return []packageManagerUpdate{
		{Name: mgrApt, NeedsSudo: true, Commands: [][]string{
			{"apt-get", subcommandUpdate},
			{"apt-get", subcommandUpgrade, "-y"},
		}, Description: "Update apt package lists and upgrade all packages"},

		{Name: mgrFlatpak, NeedsSudo: false, Commands: [][]string{
			{mgrFlatpak, subcommandUpdate, "-y"},
		}, Description: "Update all Flatpak applications"},

		{Name: mgrSnap, NeedsSudo: true, Commands: [][]string{
			{mgrSnap, "refresh"},
		}, Description: "Refresh all snap packages"},

		{Name: mgrDnf, NeedsSudo: true, Commands: [][]string{
			{mgrDnf, subcommandUpgrade, "-y"},
		}, Description: "Upgrade all dnf packages"},

		{Name: mgrYum, NeedsSudo: true, Commands: [][]string{
			{mgrYum, subcommandUpdate, "-y"},
		}, Description: "Update all yum packages"},

		{Name: mgrPacman, NeedsSudo: true, Commands: [][]string{
			{mgrPacman, "-Syu", "--noconfirm"},
		}, Description: "Synchronize and upgrade all pacman packages"},

		{Name: mgrBrew, NeedsSudo: false, Commands: [][]string{
			{mgrBrew, subcommandUpdate},
			{mgrBrew, subcommandUpgrade},
		}, Description: "Update Homebrew and upgrade all formulae and casks"},

		{Name: mgrChoco, NeedsSudo: false, Commands: [][]string{
			{mgrChoco, subcommandUpgrade, "all", "-y"},
		}, Description: "Upgrade all Chocolatey packages"},

		{Name: mgrWinget, NeedsSudo: false, Commands: [][]string{
			{mgrWinget, subcommandUpgrade, "--all", "--accept-source-agreements", "--accept-package-agreements"},
		}, Description: "Upgrade all winget packages"},

		{Name: mgrNpm, NeedsSudo: false, Commands: [][]string{
			{mgrNpm, subcommandUpdate, "-g"},
		}, Description: "Update all globally installed npm packages"},

		{Name: mgrPipx, NeedsSudo: false, Commands: [][]string{
			{mgrPipx, "upgrade-all"},
		}, Description: "Upgrade all pipx-installed applications"},

		{Name: mgrGem, NeedsSudo: false, Commands: [][]string{
			{mgrGem, subcommandUpdate},
		}, Description: "Update all installed Ruby gems"},
	}
}

// normalizeManagerNames trims and lower-cases --managers values, dropping
// duplicates while keeping the order they were given in.
func normalizeManagerNames(names []string) []string {
	var normalized []string
	for _, name := range names {
		name = strings.TrimSpace(strings.ToLower(name))
		if !slices.Contains(normalized, name) {
			normalized = append(normalized, name)
		}
	}
	return normalized
}

// validateRequestedManagers rejects --managers names that allbctl cannot
// update on any system. Silently skipping them would turn a typo into a
// successful run that updated nothing.
func validateRequestedManagers(registry []packageManagerUpdate, requested []string) error {
	supported := updateManagerNames(registry)

	var unknown []string
	for _, name := range requested {
		if !slices.Contains(supported, name) {
			unknown = append(unknown, strconv.Quote(name))
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	return usageErrorf("invalid --managers: %s cannot be updated by allbctl (supported: %s)",
		strings.Join(unknown, ", "), strings.Join(supported, ", "))
}

// selectUpdatableManagers picks the registry entries that are detected and,
// when requested is non-empty, were asked for. notDetected lists the
// requested managers that are not installed on this system, in the order
// they were requested.
func selectUpdatableManagers(
	registry []packageManagerUpdate, detected, requested []string,
) (selected []packageManagerUpdate, notDetected []string) {
	for _, mgr := range registry {
		if !slices.Contains(detected, mgr.Name) {
			continue
		}
		if len(requested) > 0 && !slices.Contains(requested, mgr.Name) {
			continue
		}
		selected = append(selected, mgr)
	}

	for _, name := range requested {
		if !slices.Contains(detected, name) {
			notDetected = append(notDetected, name)
		}
	}
	return selected, notDetected
}

// formatUpdateCommand renders a command as the user would type it.
func formatUpdateCommand(args []string, needsSudo bool) string {
	command := strings.Join(args, " ")
	if needsSudo {
		return "sudo " + command
	}
	return command
}

// runUpdateCommand executes a single update command, optionally with sudo
func runUpdateCommand(ctx context.Context, args []string, needsSudo bool) error {
	if needsSudo {
		if !exists("sudo") {
			return errors.New("sudo is required but not found on PATH")
		}
		args = append([]string{"sudo"}, args...)
	}

	// Deliberately not pkg/proc: an upgrade is interactive (sudo password
	// and confirmation prompts need the terminal on stdin) and runs for
	// minutes, so proc's empty stdin and deadline would break it. The
	// context still bounds it: cancelling (Ctrl-C) interrupts the command.
	//nolint:gosec // G204: argv comes from the hardcoded registry in getUpdatableManagers, never from user input
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	// Ask the package manager to stop cleanly so it can release its locks;
	// it is only killed if it ignores that for updateInterruptGrace.
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			// os.Interrupt cannot be sent on Windows.
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = updateInterruptGrace
	return cmd.Run()
}

// updateRun is one invocation of `allbctl update`: its options and the
// host access it needs, which tests replace with fakes.
type updateRun struct {
	dryRun bool
	// requested is the validated, normalised --managers list; empty means
	// every detected manager.
	requested []string
	registry  []packageManagerUpdate
	// detected names the package managers installed on this system.
	detected []string
	// pending returns the number of updates a manager has waiting, or 0.
	pending func(ctx context.Context, manager string) int
	// execute updates one manager.
	execute func(ctx context.Context, mgr packageManagerUpdate) error
}

// newUpdateRun returns an updateRun that acts on the real host.
func newUpdateRun(dryRun bool, requested []string) updateRun {
	return updateRun{
		dryRun:    dryRun,
		requested: requested,
		registry:  getUpdatableManagers(),
		detected:  getDetectedPackageManagers(),
		pending:   freshUpdateCount,
		execute:   runManagerUpdate,
	}
}

// Reasons a manager was not updated.
const (
	skipNotDetected = "not detected on this system"
	skipInterrupted = "interrupted"
)

// run updates the selected managers and prints a summary. It returns an
// error when any manager failed or the run was interrupted; a dry run
// executes nothing and so cannot fail for either reason.
func (u updateRun) run(ctx context.Context) error {
	managers, notDetected := selectUpdatableManagers(u.registry, u.detected, u.requested)
	skipped := make([]updateResult, 0, len(notDetected))
	for _, name := range notDetected {
		fmt.Printf("Skipping %s: %s\n", name, skipNotDetected)
		skipped = append(skipped, updateResult{Manager: name, Outcome: updateSkipped, Reason: skipNotDetected})
	}

	if len(managers) == 0 {
		fmt.Println("No updatable package managers detected on this system.")
		return nil
	}

	u.printPlan(ctx, managers)

	telemetry.Logger.InfoContext(ctx, "update.start",
		"managers", updateManagerNames(managers),
		"dry_run", u.dryRun,
	)

	if u.dryRun {
		printUpdateDryRun(managers)
		return nil
	}

	summary := summarizeUpdate(append(skipped, runManagerUpdates(ctx, managers, u.execute)...))

	telemetry.Logger.InfoContext(ctx, "update.finish",
		"succeeded", resultManagers(summary.succeeded),
		"failed", resultManagers(summary.failed),
		"skipped", resultManagers(summary.skipped),
		"succeeded_count", len(summary.succeeded),
		"failed_count", len(summary.failed),
	)

	fmt.Println("---")
	for _, line := range summary.lines() {
		fmt.Println(line)
	}
	return summary.err(ctx.Err() != nil)
}

// updateOutcome is what happened to one package manager.
type updateOutcome int

const (
	updateSucceeded updateOutcome = iota
	updateFailed
	// updateSkipped: the manager was never started.
	updateSkipped
)

// updateResult is the outcome of one package manager.
type updateResult struct {
	Manager string
	Outcome updateOutcome
	// Err is why a failed manager failed.
	Err error
	// Reason is why a skipped manager was skipped.
	Reason string
}

// updateSummary groups the results of a run by outcome, each group in the
// order the managers were handled.
type updateSummary struct {
	succeeded []updateResult
	failed    []updateResult
	skipped   []updateResult
}

func summarizeUpdate(results []updateResult) updateSummary {
	var summary updateSummary
	for _, result := range results {
		switch result.Outcome {
		case updateSucceeded:
			summary.succeeded = append(summary.succeeded, result)
		case updateFailed:
			summary.failed = append(summary.failed, result)
		case updateSkipped:
			summary.skipped = append(summary.skipped, result)
		}
	}
	return summary
}

func resultManagers(results []updateResult) []string {
	names := make([]string, 0, len(results))
	for _, result := range results {
		names = append(names, result.Manager)
	}
	return names
}

// lines renders the summary printed at the end of a run: one line per
// outcome that occurred.
func (s updateSummary) lines() []string {
	var lines []string
	if len(s.succeeded) > 0 {
		lines = append(lines, "Updated successfully: "+strings.Join(resultManagers(s.succeeded), ", "))
	}
	if len(s.failed) > 0 {
		lines = append(lines, "Failed: "+strings.Join(resultManagers(s.failed), ", "))
	}
	if len(s.skipped) > 0 {
		skipped := make([]string, 0, len(s.skipped))
		for _, result := range s.skipped {
			skipped = append(skipped, fmt.Sprintf("%s (%s)", result.Manager, result.Reason))
		}
		lines = append(lines, "Skipped: "+strings.Join(skipped, ", "))
	}
	return lines
}

// err is the exit decision for a run: nil when every manager that was
// started succeeded, an error wrapping errInterrupted when a signal cut the
// run short, and otherwise an error naming each failed manager and why.
// Skipped managers never make a run fail.
func (s updateSummary) err(interrupted bool) error {
	if interrupted {
		return fmt.Errorf("%w: not every package manager was updated", errInterrupted)
	}
	if len(s.failed) == 0 {
		return nil
	}

	var message strings.Builder
	message.WriteString(updateFailureMessage(len(s.failed), len(s.succeeded)+len(s.failed)))
	for _, result := range s.failed {
		fmt.Fprintf(&message, "\n  - %s: %v", result.Manager, result.Err)
	}
	return errors.New(message.String())
}

// updateFailureMessage heads the list of managers that failed.
func updateFailureMessage(failed, attempted int) string {
	return fmt.Sprintf("%d of %s failed to update:", failed, quantity(attempted, "package manager"))
}

func updateManagerNames(managers []packageManagerUpdate) []string {
	names := make([]string, 0, len(managers))
	for _, mgr := range managers {
		names = append(names, mgr.Name)
	}
	return names
}

// printPlan lists the managers about to be updated with the number of
// pending updates, where that is known.
func (u updateRun) printPlan(ctx context.Context, managers []packageManagerUpdate) {
	fmt.Println("Package managers to update:")
	for _, mgr := range managers {
		fmt.Println(formatUpdatePlanLine(mgr, u.pending(ctx, mgr.Name)))
	}
	fmt.Println()
}

func formatUpdatePlanLine(mgr packageManagerUpdate, updateCount int) string {
	line := fmt.Sprintf("  %-12s %s", mgr.Name+":", mgr.Description)
	if updateCount > 0 {
		line += fmt.Sprintf(" (%s available)", quantity(updateCount, "update"))
	}
	return line
}

func printUpdateDryRun(managers []packageManagerUpdate) {
	fmt.Println("Dry run — commands that would be executed:")
	fmt.Println()
	for _, mgr := range managers {
		fmt.Printf("  # %s\n", mgr.Description)
		for _, cmdArgs := range mgr.Commands {
			fmt.Printf("  %s\n", formatUpdateCommand(cmdArgs, mgr.NeedsSudo))
		}
		fmt.Println()
	}
}

// runManagerUpdates updates each manager in turn with execute and returns
// one result per manager, in order. A failure does not stop the managers
// after it. Managers still queued when ctx is cancelled are not started and
// are reported as skipped.
func runManagerUpdates(
	ctx context.Context,
	managers []packageManagerUpdate,
	execute func(ctx context.Context, mgr packageManagerUpdate) error,
) []updateResult {
	results := make([]updateResult, 0, len(managers))
	for _, mgr := range managers {
		if ctx.Err() != nil {
			results = append(results, updateResult{Manager: mgr.Name, Outcome: updateSkipped, Reason: skipInterrupted})
			continue
		}

		fmt.Printf("==> Updating %s...\n", mgr.Name)
		if err := execute(ctx, mgr); err != nil {
			// The cause is reported once, on stderr, when the command
			// returns; the package manager has already printed its own.
			fmt.Printf("  %s failed to update\n", mgr.Name)
			results = append(results, updateResult{Manager: mgr.Name, Outcome: updateFailed, Err: err})
		} else {
			results = append(results, updateResult{Manager: mgr.Name, Outcome: updateSucceeded})
		}
		fmt.Println()
	}
	return results
}

// runManagerUpdate runs one manager's commands in order, stopping at the
// first failure, and records the outcome on a span.
func runManagerUpdate(ctx context.Context, mgr packageManagerUpdate) error {
	ctx, span := otel.Tracer(tracerName).Start(ctx,
		"update.manager",
		trace.WithAttributes(
			attribute.String("manager", mgr.Name),
			attribute.Bool("needs_sudo", mgr.NeedsSudo),
		),
	)
	defer span.End()

	// Whatever happens next, the cached count of outdated packages no
	// longer describes this manager.
	defer updateAnswers.forget(ctx, answerKindOutdatedCount, mgr.Name)

	for _, cmdArgs := range mgr.Commands {
		fmt.Printf("  Running: %s\n", formatUpdateCommand(cmdArgs, mgr.NeedsSudo))

		if err := runUpdateCommand(ctx, cmdArgs, mgr.NeedsSudo); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			telemetry.Logger.InfoContext(ctx, "update.manager.failed", "manager", mgr.Name)
			return err
		}
	}

	span.SetStatus(codes.Ok, "")
	telemetry.Logger.InfoContext(ctx, "update.manager.succeeded", "manager", mgr.Name)
	return nil
}
