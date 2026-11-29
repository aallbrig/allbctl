package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/aallbrig/allbctl/pkg/proc"
)

const (
	// slowUpdateCheckTimeout bounds update checks that refresh remote
	// metadata before answering (dnf, brew, winget, ...).
	slowUpdateCheckTimeout = 30 * time.Second

	// osUpdateCheckTimeout bounds the operating system's own update scan,
	// which contacts the vendor's update service.
	osUpdateCheckTimeout = 60 * time.Second

	// updatesAvailableExitCode is what `dnf check-update` and
	// `yum check-update` exit with when updates are pending.
	updatesAvailableExitCode = 100
)

// updateCheck counts the pending updates of one package manager.
type updateCheck func(ctx context.Context) (int, error)

// packageUpdateChecks maps a package manager to its pending-update check.
// Managers without an entry (pipx, cargo, go, ...) have no cheap way to
// report outdated packages and are treated as up to date.
var packageUpdateChecks = map[string]updateCheck{
	// `apt list` reads the existing cache; refreshing it would need sudo.
	mgrApt:     commandUpdateCheck(proc.DefaultTimeout, countLinesAfterHeader, "apt", "list", "--upgradable"),
	mgrFlatpak: commandUpdateCheck(proc.DefaultTimeout, countOutputLines, "flatpak", "remote-ls", "--updates", "--app"),
	mgrSnap:    commandUpdateCheck(proc.DefaultTimeout, countLinesAfterHeader, "snap", "refresh", "--list"),
	mgrDnf:     commandUpdateCheck(slowUpdateCheckTimeout, countOutputLines, "dnf", "check-update", "-q"),
	mgrYum:     commandUpdateCheck(slowUpdateCheckTimeout, countOutputLines, "yum", "check-update", "-q"),
	mgrPacman:  commandUpdateCheck(slowUpdateCheckTimeout, countOutputLines, "checkupdates"),
	mgrBrew:    commandUpdateCheck(slowUpdateCheckTimeout, countOutputLines, "brew", "outdated"),
	mgrChoco:   commandUpdateCheck(slowUpdateCheckTimeout, countOutputLines, "choco", "outdated", "-r"),
	mgrWinget: commandUpdateCheck(slowUpdateCheckTimeout, countWingetUpgrades,
		"winget", "upgrade", "--accept-source-agreements"),
	mgrNpm: checkNpmUpdates,
	mgrPip: checkPipUpdates,
}

// checkPackageUpdates checks if packages have available updates for a given package manager
func checkPackageUpdates(ctx context.Context, manager string) (int, error) {
	check, ok := packageUpdateChecks[manager]
	if !ok {
		return 0, nil
	}
	return check(ctx)
}

// commandUpdateCheck builds an updateCheck that runs a command and counts
// the pending updates in its standard output.
func commandUpdateCheck(timeout time.Duration, count func(output string) int, name string, args ...string) updateCheck {
	return func(ctx context.Context) (int, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		output, err := proc.Output(ctx, name, args...)
		if err != nil && !exitedWithUpdatesAvailable(err) {
			return 0, fmt.Errorf("checking %s updates: %w", name, err)
		}
		return count(string(output)), nil
	}
}

// exitedWithUpdatesAvailable reports whether err is a command exiting with
// updatesAvailableExitCode, which is an answer rather than a failure.
func exitedWithUpdatesAvailable(err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && exitErr.ExitCode() == updatesAvailableExitCode
}

// countOutputLines counts one pending update per non-empty line.
func countOutputLines(output string) int {
	return countNonEmptyLines(strings.Split(output, "\n"))
}

// countLinesAfterHeader counts non-empty lines after a one-line header such
// as apt's "Listing..." or snap's column titles.
func countLinesAfterHeader(output string) int {
	return max(countOutputLines(output)-1, 0)
}

var (
	wingetSeparatorRe = regexp.MustCompile(`^-{3,}$`)
	wingetFooterRe    = regexp.MustCompile(`^\d+ upgrades? available`)
)

// countWingetUpgrades counts the rows of the first table `winget upgrade`
// prints: the lines between the dashed separator and the
// "N upgrades available." footer.
func countWingetUpgrades(output string) int {
	count := 0
	inTable := false
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case !inTable:
			inTable = wingetSeparatorRe.MatchString(line)
		case line == "" || wingetFooterRe.MatchString(line):
			return count
		default:
			count++
		}
	}
	return count
}

func checkNpmUpdates(ctx context.Context) (int, error) {
	// npm exits non-zero when anything is outdated but still prints the
	// JSON report, so only an empty report is a failure.
	output, err := proc.Output(ctx, "npm", "outdated", "-g", "--json")
	if err != nil && len(output) == 0 {
		return 0, fmt.Errorf("checking npm updates: %w", err)
	}
	return countJSONObjectKeys(output)
}

// countJSONObjectKeys counts the top-level keys of a JSON object, which is
// how `npm outdated --json` lists outdated packages.
func countJSONObjectKeys(data []byte) (int, error) {
	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil {
		return 0, fmt.Errorf("parsing outdated report: %w", err)
	}
	return len(object), nil
}

func checkPipUpdates(ctx context.Context) (int, error) {
	output, err := proc.Output(ctx, getCommandForManager(mgrPip), "list", "--outdated", "--format=json")
	if err != nil {
		return 0, fmt.Errorf("checking pip updates: %w", err)
	}
	return countJSONArrayItems(output)
}

// countJSONArrayItems counts the elements of a JSON array, which is how
// `pip list --outdated --format=json` lists outdated packages.
func countJSONArrayItems(data []byte) (int, error) {
	var items []any
	if err := json.Unmarshal(data, &items); err != nil {
		return 0, fmt.Errorf("parsing outdated report: %w", err)
	}
	return len(items), nil
}

// checkOSUpdates checks for operating system updates
func checkOSUpdates(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, osUpdateCheckTimeout)
	defer cancel()

	switch runtime.GOOS {
	case goosLinux:
		return checkLinuxUpdates(ctx)
	case goosWindows:
		return checkWindowsUpdates(ctx)
	case goosDarwin:
		return checkMacOSUpdates(ctx)
	default:
		return 0, nil
	}
}

func checkLinuxUpdates(ctx context.Context) (int, error) {
	if !exists("lsb_release") {
		// Without it the distribution, and so its package manager, is unknown.
		return 0, nil
	}
	distro, err := proc.OutputString(ctx, "lsb_release", "-is")
	if err != nil {
		return 0, fmt.Errorf("detecting linux distribution: %w", err)
	}
	return checkPackageUpdates(ctx, linuxDistroPackageManager(distro))
}

// linuxDistroPackageManager maps an `lsb_release -is` distributor ID to the
// package manager that carries its system updates, or "" when unknown.
func linuxDistroPackageManager(distro string) string {
	distro = strings.ToLower(strings.TrimSpace(distro))
	switch {
	case strings.Contains(distro, "ubuntu"), strings.Contains(distro, "mint"):
		return mgrApt
	case strings.Contains(distro, "fedora"):
		return mgrDnf
	case strings.Contains(distro, "arch"):
		return mgrPacman
	default:
		return ""
	}
}

func checkWindowsUpdates(ctx context.Context) (int, error) {
	// Get-WindowsUpdate comes from the PSWindowsUpdate module.
	output, err := proc.OutputString(ctx, "powershell", "-Command",
		"Get-WindowsUpdate -AcceptAll -IgnoreReboot | Measure-Object | Select-Object -ExpandProperty Count")
	if err != nil {
		return 0, fmt.Errorf("checking windows updates: %w", err)
	}

	count, err := strconv.Atoi(output)
	if err != nil {
		return 0, fmt.Errorf("parsing windows update count: %w", err)
	}
	return count, nil
}

func checkMacOSUpdates(ctx context.Context) (int, error) {
	output, err := proc.Output(ctx, "softwareupdate", "-l")
	if err != nil {
		return 0, fmt.Errorf("checking macOS updates: %w", err)
	}
	return countSoftwareUpdateLabels(string(output)), nil
}

// countSoftwareUpdateLabels counts the "* Label:" (or, on older macOS,
// "* Title:") entries of `softwareupdate -l`.
func countSoftwareUpdateLabels(output string) int {
	return countLines(strings.Split(output, "\n"), func(line string) bool {
		return strings.Contains(line, "* Label:") || strings.Contains(line, "* Title:")
	})
}
