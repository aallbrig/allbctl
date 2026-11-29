package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/aallbrig/allbctl/pkg/proc"
)

const (
	// slowUpdateCheckTimeout bounds update checks that refresh remote
	// metadata before answering (dnf, brew, winget, ...).
	slowUpdateCheckTimeout = 30 * time.Second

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
	mgrBrew:    brewUpdateCheck,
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

// brewOutdatedEnv keeps `brew outdated` to reading what is already on disk:
// no `brew update` first, no analytics ping, no hints.
var brewOutdatedEnv = []string{
	"HOMEBREW_NO_AUTO_UPDATE=1",
	"HOMEBREW_NO_ANALYTICS=1",
	"HOMEBREW_NO_ENV_HINTS=1",
}

// brewOutdatedArgs prints one outdated formula or cask per line, names only.
var brewOutdatedArgs = []string{"outdated", "--quiet"}

func brewUpdateCheck(ctx context.Context) (int, error) {
	check := envCommandUpdateCheck(slowUpdateCheckTimeout, brewOutdatedEnv, countOutputLines, mgrBrew, brewOutdatedArgs...)
	return check(ctx)
}

// commandUpdateCheck builds an updateCheck that runs a command and counts
// the pending updates in its standard output.
func commandUpdateCheck(timeout time.Duration, count func(output string) int, name string, args ...string) updateCheck {
	return envCommandUpdateCheck(timeout, nil, count, name, args...)
}

// envCommandUpdateCheck is commandUpdateCheck with extra "KEY=value"
// variables in the command's environment.
func envCommandUpdateCheck(
	timeout time.Duration, env []string, count func(output string) int, name string, args ...string,
) updateCheck {
	return func(ctx context.Context) (int, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		output, err := proc.OutputEnv(ctx, env, name, args...)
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

// pipOutdatedArgs asks pip which packages are outdated. pip looks every
// installed package up on PyPI, so the look-ups get a short timeout and one
// retry instead of pip's 15 seconds and five retries each, and pip does not
// additionally check for a newer pip.
var pipOutdatedArgs = []string{
	"list", "--outdated", "--format=json",
	"--disable-pip-version-check", "--timeout", "5", "--retries", "1",
}

func checkPipUpdates(ctx context.Context) (int, error) {
	output, err := proc.Output(ctx, getCommandForManager(mgrPip), pipOutdatedArgs...)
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
