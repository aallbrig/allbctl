package cmd

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"

	"github.com/aallbrig/allbctl/pkg/output"
)

// packageReport is what was learned about one package manager.
type packageReport struct {
	Manager   string
	Installed bool
	// Listing is the manager's own listing of what it has installed: ""
	// when there is none, or an "Error running ..." message.
	Listing     string
	UpdateCount int
	// Count is the number of packages, for a report gathered without the
	// listing (see gatherPackageCounts).
	Count int
}

// packageCount is the number of packages the manager has installed.
func (r packageReport) packageCount() int {
	if r.Listing != "" && !r.failed() {
		return countPackages(r.Manager, r.Listing)
	}
	return r.Count
}

// failed reports whether the manager's listing command failed.
func (r packageReport) failed() bool {
	return strings.HasPrefix(r.Listing, errorRunningPrefix)
}

// hostPackageManagers names the registry's package managers that apply to
// goos, installed or not, in registry order.
func hostPackageManagers(goos string) []string {
	return detectPackageManagers(goos, func(packageManager) bool { return true })
}

// gatherPackageReports asks every named manager that is installed for its
// listing and its pending updates, concurrently, and returns one report per
// name in the order given.
func gatherPackageReports(
	ctx context.Context, managers []string, installed func(manager string) bool, probes packageProbes,
) []packageReport {
	return mapConcurrently(ctx, statusProbeWorkers, managers, func(ctx context.Context, manager string) packageReport {
		report := packageReport{Manager: manager, Installed: installed(manager)}
		if !report.Installed {
			return report
		}

		var wg sync.WaitGroup
		wg.Go(func() { report.UpdateCount = probes.updates(ctx, manager) })
		report.Listing = probes.list(ctx, manager)
		wg.Wait()
		return report
	})
}

// gatherPackageCounts is gatherPackageReports without the listings: only
// the number of packages of every installed manager is asked for, which the
// host answers from its cache while nothing was installed or removed.
func gatherPackageCounts(
	ctx context.Context, managers []string, installed func(manager string) bool, probes packageProbes,
) []packageReport {
	return mapConcurrently(ctx, statusProbeWorkers, managers, func(ctx context.Context, manager string) packageReport {
		report := packageReport{Manager: manager, Installed: installed(manager)}
		if !report.Installed {
			return report
		}

		var wg sync.WaitGroup
		wg.Go(func() { report.UpdateCount = probes.updates(ctx, manager) })
		report.Count = probes.packageCount(ctx, manager)
		wg.Wait()
		return report
	})
}

// packageManagerInstalled reports whether the named manager's executable is
// on PATH.
func packageManagerInstalled(manager string) bool {
	pm, known := findPackageManager(manager)
	return known && pm.installed()
}

// gatherPackagesData reports on the package managers of this operating
// system, or on only when it names one. A manager named explicitly must be
// usable: the errors are those of the text output.
func gatherPackagesData(ctx context.Context, only string, withListing bool) (output.PackagesData, error) {
	managers := hostPackageManagers(runtime.GOOS)
	if only != "" {
		if err := requirePackageManager(ctx, only); err != nil {
			return output.PackagesData{}, err
		}
		managers = []string{only}
	}

	if !withListing && only == "" {
		return packagesData(gatherPackageCounts(ctx, managers, packageManagerInstalled, hostPackageProbes), false), nil
	}

	reports := gatherPackageReports(ctx, managers, packageManagerInstalled, hostPackageProbes)
	if only != "" && reports[0].failed() {
		return output.PackagesData{}, listingFailedError(only, reports[0].Listing)
	}
	return packagesData(reports, true), nil
}

// listingFailedError turns the in-band "Error running ..." listing of a
// manager into the command's failure.
func listingFailedError(manager, listing string) error {
	failure, _, _ := strings.Cut(listing, "\n")
	return fmt.Errorf("listing %s packages: %s", manager, failure)
}

// packagesData converts the reports, in order. The raw listing lines are
// only included when withListing is set.
func packagesData(reports []packageReport, withListing bool) output.PackagesData {
	managers := make([]output.PackageSource, 0, len(reports))
	for _, report := range reports {
		source := output.PackageSource{
			Name:         report.Manager,
			Installed:    report.Installed,
			Unit:         packageUnit(report.Manager),
			QueryCommand: getQueryCommand(report.Manager),
		}
		source.PackageCount = report.packageCount()
		if withListing && report.Listing != "" && !report.failed() {
			source.Listing = listingLines(report.Listing)
		}
		// As in the text summary, updates of a manager with nothing
		// installed are not reported.
		if source.PackageCount > 0 {
			source.UpdatesAvailable = report.UpdateCount
		}
		managers = append(managers, source)
	}
	return output.PackagesData{Managers: managers}
}

// listingLines splits a listing into its lines, without line endings.
func listingLines(listing string) []string {
	lines := strings.Split(listing, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, "\r")
	}
	return lines
}
