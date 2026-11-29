package cmd

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/aallbrig/allbctl/pkg/telemetry"
)

var detailFlag bool

// ListPackagesCmd represents the list-packages command
var ListPackagesCmd = &cobra.Command{
	Use:   "list-packages [package-manager]",
	Short: "Show package count summary from all detected package managers",
	Long: `Show package count summary from all detected package managers.

By default, shows the same summary as the 'Packages:' section in 'allbctl status'.

For system package managers (apt, yum, brew, chocolatey, etc.), only explicitly
installed packages are counted, not their dependencies.

For programming runtime package managers (npm, pip, gem, etc.), only globally
installed packages are counted.

If a package manager is not detected on the system, it will not be displayed.

Use --detail flag to see the full list of all installed packages.

You can also specify a specific package manager to list only its packages:
  allbctl list-packages apt
  allbctl list-packages npm
  allbctl list-packages flatpak`,
	Args: atMostOneArg,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, span := otel.Tracer(tracerName).Start(commandContext(cmd), "status.list-packages")
		defer span.End()
		return listInstalledPackages(ctx, args)
	},
}

func init() {
	ListPackagesCmd.Flags().BoolVarP(&detailFlag, "detail", "d", false, "Show detailed list of all packages instead of just counts")
}

// PackageResult holds package count results for a single package manager
type PackageResult struct {
	Manager     string
	Count       int
	UpdateCount int
	Index       int
}

// PackageSummaryFuture represents an ongoing package detection operation
type PackageSummaryFuture struct {
	resultChan chan PackageResult
	managers   []string
}

// startPackageSummary initiates package detection in the background and
// returns a future that can be used to retrieve results later. Cancelling
// ctx abandons the outstanding package manager queries.
func startPackageSummary(ctx context.Context) *PackageSummaryFuture {
	managers := getDetectedPackageManagers()

	if len(managers) == 0 {
		return nil
	}

	resultChan := make(chan PackageResult, len(managers))

	// Launch goroutines to count packages in parallel
	for i, m := range managers {
		go func() {
			resultChan <- summarizePackageManager(ctx, m, i)
		}()
	}

	return &PackageSummaryFuture{
		resultChan: resultChan,
		managers:   managers,
	}
}

func summarizePackageManager(ctx context.Context, manager string, idx int) PackageResult {
	result := PackageResult{Manager: manager, Index: idx}
	pkgs := getPackages(ctx, manager)
	if pkgs == "" {
		return result
	}
	result.Count = countPackages(manager, pkgs)
	result.UpdateCount = availableUpdateCount(ctx, manager)
	return result
}

// availableUpdateCount is the number of pending updates for manager, or 0
// when that cannot be determined. The count is only a hint next to the
// package total, so a failed check is logged and otherwise ignored.
func availableUpdateCount(ctx context.Context, manager string) int {
	count, err := checkPackageUpdates(ctx, manager)
	if err != nil {
		telemetry.Logger.DebugContext(ctx, "packages.update-check.failed",
			"manager", manager,
			"error", err.Error(),
		)
		return 0
	}
	return count
}

// PrintResults waits for all package detection to complete and prints the results
func (f *PackageSummaryFuture) PrintResults() {
	if f == nil {
		fmt.Println("  No package managers detected")
		return
	}

	// Collect all results
	resultMap := make(map[string]PackageResult)
	for range f.managers {
		result := <-f.resultChan
		resultMap[result.Manager] = result
	}
	close(f.resultChan)

	// Print in original order with results
	for _, m := range f.managers {
		result := resultMap[m]
		if result.Count > 0 {
			fmt.Println("  " + formatPackageCount(m, result.Count, result.UpdateCount))
		}
	}
}

// formatPackageCount renders one summary row, e.g.
// "brew:           42 packages (3 want updates)".
func formatPackageCount(manager string, count, updateCount int) string {
	line := fmt.Sprintf("%-15s %d %s", manager+":", count, packageUnit(manager))
	if updateCount > 0 {
		line += fmt.Sprintf(" (%d want updates)", updateCount)
	}
	return line
}

func listInstalledPackages(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return listPackagesForManager(ctx, args[0])
	}
	listPackagesForAllManagers(ctx)
	return nil
}

// packageManagerNames returns the name of every supported package manager.
func packageManagerNames() []string {
	names := make([]string, 0, len(packageManagers))
	for _, pm := range packageManagers {
		names = append(names, pm.name)
	}
	return names
}

// listPackagesForManager prints the full listing of one requested manager.
// A name allbctl does not know is a usage error; a known manager that is not
// installed is a failure, because the caller asked about it specifically.
func listPackagesForManager(ctx context.Context, manager string) error {
	if _, known := findPackageManager(manager); !known {
		return usageErrorf("unknown package manager %q (supported: %s)",
			manager, strings.Join(packageManagerNames(), ", "))
	}

	if !exists(getCommandForManager(manager)) {
		telemetry.Logger.InfoContext(ctx, "status.list-packages",
			"manager", manager,
			"found", false,
		)
		return fmt.Errorf("package manager %q not found on this system", manager)
	}

	pkgs := getPackages(ctx, manager)
	if strings.HasPrefix(pkgs, errorRunningPrefix) {
		// getPackages reports a failed listing in-band; asked about one
		// manager specifically, that is the command's failure.
		failure, _, _ := strings.Cut(pkgs, "\n")
		return fmt.Errorf("listing %s packages: %s", manager, failure)
	}

	count := 0
	if pkgs == "" {
		fmt.Printf("No packages found for %s\n", manager)
		fmt.Printf("\nCommand: %s\n", getQueryCommand(manager))
	} else {
		fmt.Printf("Packages installed via %s:\n", manager)
		fmt.Println(pkgs)
		fmt.Printf("\nCommand: %s\n", getQueryCommand(manager))
		if detailFlag {
			printRecentPackages(ctx, manager)
		}
		count = countPackages(manager, pkgs)
	}

	telemetry.Logger.InfoContext(ctx, "status.list-packages",
		"manager", manager,
		"found", true,
		"package_count", count,
	)
	return nil
}

// printRecentPackages shows the most recent installations, where the
// manager can report them.
func printRecentPackages(ctx context.Context, manager string) {
	recent := getRecentPackages(ctx, manager)
	if recent == "" {
		return
	}
	fmt.Printf("\nLast 5 installed packages:\n")
	fmt.Print(recent)
	if recentCmd := getRecentPackagesCommand(manager); recentCmd != "" {
		fmt.Printf("\nCommand: %s\n", recentCmd)
	}
}

// listPackagesForAllManagers prints every detected manager: counts by
// default, full listings with --detail.
func listPackagesForAllManagers(ctx context.Context) {
	managers := getDetectedPackageManagers()

	if len(managers) == 0 {
		fmt.Println("No known package managers detected.")
		telemetry.Logger.InfoContext(ctx, "status.list-packages", "manager_count", 0)
		return
	}

	listings := collectPackages(ctx, managers)
	totalPackages := 0
	for i, m := range managers {
		pkgs := listings[i]
		if pkgs == "" {
			continue
		}
		count := countPackages(m, pkgs)
		totalPackages += count
		if detailFlag {
			fmt.Printf("Packages installed via %s:\n", m)
			fmt.Println(pkgs)
			fmt.Println()
		} else {
			// No indentation for the direct command.
			fmt.Println(formatPackageCount(m, count, 0))
		}
	}
	if !detailFlag {
		fmt.Println("\nUse --detail flag to see the full list of all installed packages.")
		fmt.Println("Or specify a package manager: allbctl status list-packages <manager>")
	}

	telemetry.Logger.InfoContext(ctx, "status.list-packages",
		"manager_count", len(managers),
		"total_packages", totalPackages,
	)
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.Int("packages.manager_count", len(managers)),
		attribute.Int("packages.total", totalPackages),
	)
}

// collectPackages queries every manager concurrently and returns the
// listings in the order of managers.
func collectPackages(ctx context.Context, managers []string) []string {
	listings := make([]string, len(managers))
	var wg sync.WaitGroup
	for i, m := range managers {
		wg.Go(func() {
			listings[i] = getPackages(ctx, m)
		})
	}
	wg.Wait()
	return listings
}
