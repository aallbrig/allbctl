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

	"github.com/aallbrig/allbctl/pkg/outputschema"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

var detailFlag bool

// ListPackagesCmd represents the list-packages command
var ListPackagesCmd = &cobra.Command{
	Use:   "list-packages [package-manager]",
	Short: "Show package count summary from all detected package managers",
	Long: `Show package count summary from all detected package managers.

By default, shows one line per package manager with the number of packages it
has installed: the counts of the 'Packages:' section in 'allbctl status',
without the "(N want updates)" hints. Checking for updates asks every package
manager (some of them over the network), so this command leaves it out; use
'allbctl status' or '--output json' (the updatesAvailable field) to see them.

For system package managers (apt, yum, brew, chocolatey, etc.), only explicitly
installed packages are counted, not their dependencies.

For programming runtime package managers (npm, pip, gem, etc.), only globally
installed packages are counted.

If a package manager is not detected on the system, it will not be displayed.

Use --detail flag to see the full list of all installed packages.

You can also specify a specific package manager to list only its packages:
  allbctl status list-packages apt
  allbctl status list-packages npm
  allbctl status list-packages flatpak`,
	Args: atMostOneArg,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, span := otel.Tracer(tracerName).Start(commandContext(cmd), "status.list-packages")
		defer span.End()
		if jsonRequested() {
			only := ""
			if len(args) > 0 {
				only = args[0]
			}
			data, err := gatherPackagesData(ctx, only, detailFlag)
			if err != nil {
				return err
			}
			return emitJSON(cmd, outputschema.KindStatusPackages, &data)
		}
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
}

// packageProbes are the two questions asked of a package manager. They
// are a seam: tests answer them with fixed samples instead of running the
// managers installed on the host.
type packageProbes struct {
	// list returns the manager's listing of installed packages.
	list func(ctx context.Context, manager string) string
	// updates returns how many of them have an update pending.
	updates func(ctx context.Context, manager string) int
	// count returns how many packages the manager has installed, 0 when
	// its listing fails. nil counts the listing.
	count func(ctx context.Context, manager string) int
}

// packageCount is the number of packages manager has installed.
func (p packageProbes) packageCount(ctx context.Context, manager string) int {
	if p.count != nil {
		return p.count(ctx, manager)
	}
	listing := p.list(ctx, manager)
	if listing == "" {
		return 0
	}
	return countPackages(manager, listing)
}

// hostPackageProbes asks the package managers installed on this host. The
// counts are served from the cache while nothing was installed or removed.
var hostPackageProbes = packageProbes{list: getPackages, updates: availableUpdateCount, count: cachedPackageCount}

// gatherPackageSummary counts the packages and pending updates of every
// given manager and returns the results in the order of managers.
// Cancelling ctx abandons the outstanding package manager queries.
func gatherPackageSummary(ctx context.Context, managers []string) []PackageResult {
	return summarizePackageManagers(ctx, managers, hostPackageProbes)
}

// summarizePackageManagers summarizes the managers concurrently, at most
// statusProbeWorkers at a time, in the order of managers.
func summarizePackageManagers(ctx context.Context, managers []string, probes packageProbes) []PackageResult {
	results := mapConcurrently(ctx, statusProbeWorkers, managers, func(ctx context.Context, manager string) PackageResult {
		return summarizePackageManager(ctx, manager, probes)
	})
	for i, manager := range managers {
		// A manager skipped after a cancellation still gets its row.
		results[i].Manager = manager
	}
	return results
}

// summarizePackageManager lists a manager's packages and counts its pending
// updates at the same time: each is a slow command (or a network look-up)
// that does not depend on the other. The update count of a manager with no
// packages is dropped.
func summarizePackageManager(ctx context.Context, manager string, probes packageProbes) PackageResult {
	result := PackageResult{Manager: manager}

	var updateCount int
	var wg sync.WaitGroup
	wg.Go(func() { updateCount = probes.updates(ctx, manager) })
	result.Count = probes.packageCount(ctx, manager)
	wg.Wait()

	if result.Count > 0 {
		result.UpdateCount = updateCount
	}
	return result
}

// availableUpdateCount is the number of pending updates for manager, or 0
// when that cannot be determined. The count is only a hint next to the
// package total, so it is served from the update cache while that holds a
// fresh one, and a failed check is logged and otherwise ignored.
func availableUpdateCount(ctx context.Context, manager string) int {
	return loggedUpdateCount(ctx, manager, cachedPackageUpdates)
}

// freshUpdateCount is availableUpdateCount asked of the package manager
// itself, whatever the cache holds: `allbctl update` is about to act on it.
func freshUpdateCount(ctx context.Context, manager string) int {
	return loggedUpdateCount(ctx, manager, checkPackageUpdates)
}

func loggedUpdateCount(ctx context.Context, manager string, check func(context.Context, string) (int, error)) int {
	count, err := check(ctx, manager)
	if err != nil {
		telemetry.Logger.DebugContext(ctx, "packages.update-check.failed",
			"manager", manager,
			"error", err.Error(),
		)
		return 0
	}
	return count
}

// formatPackageSummary renders one row per manager that has packages, in
// the order of results, each prefixed with indent: the "Packages:" block of
// `status` and the default output of `status list-packages`.
func formatPackageSummary(results []PackageResult, indent string) string {
	if len(results) == 0 {
		return indent + "No package managers detected\n"
	}

	var b strings.Builder
	for _, result := range results {
		if result.Count > 0 {
			b.WriteString(indent + formatPackageCount(result.Manager, result.Count, result.UpdateCount) + "\n")
		}
	}
	return b.String()
}

// formatPackageCount renders one summary row, e.g.
// "brew:           42 packages (3 want updates)".
func formatPackageCount(manager string, count, updateCount int) string {
	// Units are plural nouns ("packages", "models", "VMs").
	unit := strings.TrimSuffix(packageUnit(manager), "s")
	line := fmt.Sprintf("%-15s %s", manager+":", quantity(count, unit))
	if updateCount > 0 {
		line += fmt.Sprintf(" (%d %s)", updateCount, plural(updateCount, "wants an update", "want updates"))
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

// requirePackageManager checks a manager named on the command line. A name
// allbctl does not know is a usage error; a known manager that is not
// installed is a failure, because the caller asked about it specifically.
func requirePackageManager(ctx context.Context, manager string) error {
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
	return nil
}

// listPackagesForManager prints the full listing of one requested manager,
// which must pass requirePackageManager.
func listPackagesForManager(ctx context.Context, manager string) error {
	if err := requirePackageManager(ctx, manager); err != nil {
		return err
	}

	pkgs := getPackages(ctx, manager)
	if strings.HasPrefix(pkgs, errorRunningPrefix) {
		// getPackages reports a failed listing in-band; asked about one
		// manager specifically, that is the command's failure.
		return listingFailedError(manager, pkgs)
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
	results := make([]PackageResult, len(managers))
	totalPackages := 0
	for i, m := range managers {
		results[i] = PackageResult{Manager: m}
		if listings[i] != "" {
			results[i].Count = countPackages(m, listings[i])
		}
		totalPackages += results[i].Count
	}

	if detailFlag {
		fmt.Print(formatPackageListings(managers, listings))
	} else {
		// No indentation for the direct command.
		fmt.Print(formatPackageSummary(results, ""))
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

// formatPackageListings renders the full listing of every manager that has
// one, for --detail.
func formatPackageListings(managers, listings []string) string {
	var b strings.Builder
	for i, m := range managers {
		if listings[i] != "" {
			fmt.Fprintf(&b, "Packages installed via %s:\n%s\n\n", m, listings[i])
		}
	}
	return b.String()
}

// collectPackages queries the managers concurrently, at most
// statusProbeWorkers at a time, and returns the listings in the order of
// managers.
func collectPackages(ctx context.Context, managers []string) []string {
	return mapConcurrently(ctx, statusProbeWorkers, managers, getPackages)
}
