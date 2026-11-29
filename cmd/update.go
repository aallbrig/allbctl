package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"slices"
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

Examples:
  allbctl update                    # Update everything detected
  allbctl update --dry-run          # Preview what would happen
  allbctl update --managers apt,npm # Only update apt and npm`,
	Aliases: []string{"up", subcommandUpgrade},
	Run: func(cmd *cobra.Command, _ []string) {
		// Ctrl-C cancels the context, which interrupts the package manager
		// that is running and skips the ones still queued.
		ctx, stop := signal.NotifyContext(commandContext(cmd), os.Interrupt)
		defer stop()
		runUpdate(ctx)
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

// filterUpdatableManagers returns only the managers that are both detected on the system
// and present in the updatable registry, optionally filtered by the --managers flag
func filterUpdatableManagers() []packageManagerUpdate {
	detected := getDetectedPackageManagers()
	requested := normalizeManagerNames(updateManagers)

	selected, skipped := selectUpdatableManagers(getUpdatableManagers(), detected, requested)
	for _, notice := range skipped {
		fmt.Println(notice)
	}
	return selected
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

// selectUpdatableManagers picks the registry entries that are detected and,
// when requested is non-empty, were asked for. It also returns one
// "Skipping ..." notice for every requested manager that cannot be updated.
func selectUpdatableManagers(
	registry []packageManagerUpdate, detected, requested []string,
) (selected []packageManagerUpdate, skipped []string) {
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
		switch {
		case slices.ContainsFunc(selected, func(mgr packageManagerUpdate) bool { return mgr.Name == name }):
		case !slices.Contains(detected, name):
			skipped = append(skipped, fmt.Sprintf("Skipping %s: not detected on this system", name))
		default:
			skipped = append(skipped, fmt.Sprintf("Skipping %s: not a supported updatable manager", name))
		}
	}
	return selected, skipped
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

func runUpdate(ctx context.Context) {
	managers := filterUpdatableManagers()

	if len(managers) == 0 {
		fmt.Println("No updatable package managers detected on this system.")
		return
	}

	printUpdatePlan(ctx, managers)

	telemetry.Logger.InfoContext(ctx, "update.start",
		"managers", updateManagerNames(managers),
		"dry_run", updateDryRun,
	)

	// Dry run: show commands and stop
	if updateDryRun {
		printUpdateDryRun(managers)
		return
	}

	succeeded, failed := runManagerUpdates(ctx, managers)

	telemetry.Logger.InfoContext(ctx, "update.finish",
		"succeeded", succeeded,
		"failed", failed,
		"succeeded_count", len(succeeded),
		"failed_count", len(failed),
	)

	// Print summary
	fmt.Println("---")
	if len(succeeded) > 0 {
		fmt.Printf("Updated successfully: %s\n", strings.Join(succeeded, ", "))
	}
	if len(failed) > 0 {
		fmt.Printf("Failed: %s\n", strings.Join(failed, ", "))
	}
}

func updateManagerNames(managers []packageManagerUpdate) []string {
	names := make([]string, 0, len(managers))
	for _, mgr := range managers {
		names = append(names, mgr.Name)
	}
	return names
}

// printUpdatePlan lists the managers about to be updated with the number of
// pending updates, where that is known.
func printUpdatePlan(ctx context.Context, managers []packageManagerUpdate) {
	fmt.Println("Package managers to update:")
	for _, mgr := range managers {
		fmt.Println(formatUpdatePlanLine(mgr, availableUpdateCount(ctx, mgr.Name)))
	}
	fmt.Println()
}

func formatUpdatePlanLine(mgr packageManagerUpdate, updateCount int) string {
	line := fmt.Sprintf("  %-12s %s", mgr.Name+":", mgr.Description)
	if updateCount > 0 {
		line += fmt.Sprintf(" (%d updates available)", updateCount)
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

// runManagerUpdates updates each manager in turn and returns the names of
// those that succeeded and failed. Managers still queued when ctx is
// cancelled are not started.
func runManagerUpdates(ctx context.Context, managers []packageManagerUpdate) (succeeded, failed []string) {
	for _, mgr := range managers {
		if ctx.Err() != nil {
			fmt.Println("Interrupted — remaining package managers were not updated.")
			break
		}

		fmt.Printf("==> Updating %s...\n", mgr.Name)
		if err := runManagerUpdate(ctx, mgr); err != nil {
			fmt.Printf("  Error: %v\n", err)
			failed = append(failed, mgr.Name)
		} else {
			succeeded = append(succeeded, mgr.Name)
		}
		fmt.Println()
	}
	return succeeded, failed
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
