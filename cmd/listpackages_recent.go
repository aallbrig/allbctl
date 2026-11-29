package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/aallbrig/allbctl/pkg/proc"
)

const (
	dpkgRecentScript = "cat /var/log/dpkg.log /var/log/dpkg.log.1 2>/dev/null | grep ' install ' | tail -5"

	// pipRecentScript prints the five most recently modified distributions.
	pipRecentScript = "import pkg_resources; import os; " +
		"pkgs = [(p.project_name, p.version, os.stat(p.location).st_mtime) for p in pkg_resources.working_set]; " +
		"import time; pkgs_sorted = sorted(pkgs, key=lambda x: x[2], reverse=True); " +
		`[print(f'{time.strftime("%Y-%m-%d %H:%M:%S", time.localtime(p[2]))} - {p[0]} ({p[1]})') for p in pkgs_sorted[:5]]`

	pipRecentDisplay = `python3 -c "import pkg_resources; import os; ` +
		`pkgs = [(p.project_name, p.version, os.stat(p.location).st_mtime) for p in pkg_resources.working_set]; ` +
		`import time; pkgs_sorted = sorted(pkgs, key=lambda x: x[2], reverse=True); ` +
		`[print(f'{time.strftime('%Y-%m-%d %H:%M:%S', time.localtime(p[2]))} - {p[0]} ({p[1]})') for p in pkgs_sorted[:5]]"`
)

// recentPackagesQuery describes how to find a manager's most recently
// installed packages.
type recentPackagesQuery struct {
	command []string
	// display is the command as shown to the user.
	display string
	// format turns the command's output into indented display lines.
	format func(output string) string
}

var dpkgRecentQuery = recentPackagesQuery{
	// The dpkg logs record every installation.
	command: []string{"sh", "-c", dpkgRecentScript},
	display: dpkgRecentScript,
	format:  formatDpkgLogInstalls,
}

var recentPackagesQueries = map[string]recentPackagesQuery{
	mgrApt:  dpkgRecentQuery,
	mgrDpkg: dpkgRecentQuery,
	mgrNpm: {
		// npm keeps no install log; use the package directories' timestamps.
		command: []string{"sh", "-c", "ls -lt $(npm root -g 2>/dev/null) 2>/dev/null | grep '^d' | head -5"},
		display: "ls -lt $(npm root -g) 2>/dev/null | grep '^d' | head -5",
		format:  formatNpmRootListing,
	},
	mgrPip: {
		// -W ignore suppresses the pkg_resources deprecation warning.
		command: []string{"python3", "-W", "ignore::DeprecationWarning", "-c", pipRecentScript},
		display: pipRecentDisplay,
		format:  indentLines,
	},
}

// getRecentPackages returns the last few packages installed through manager,
// one indented line each, or "" when that cannot be determined.
func getRecentPackages(ctx context.Context, manager string) string {
	query, ok := recentPackagesQueries[manager]
	if !ok {
		return ""
	}
	output, err := proc.CombinedOutput(ctx, query.command[0], query.command[1:]...)
	if err != nil || strings.TrimSpace(string(output)) == "" {
		return ""
	}
	return query.format(string(output))
}

func getRecentPackagesCommand(manager string) string {
	return recentPackagesQueries[manager].display
}

// formatDpkgLogInstalls formats dpkg.log lines such as
// "2026-01-06 17:08:49 install sqlite3:amd64 <none> 3.45.1-1ubuntu2.5".
func formatDpkgLogInstalls(output string) string {
	var result strings.Builder
	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 5 {
			continue
		}
		pkgName := parts[3]
		// Remove architecture suffix
		if idx := strings.Index(pkgName, ":"); idx > 0 {
			pkgName = pkgName[:idx]
		}
		fmt.Fprintf(&result, "  %s %s - %s\n", parts[0], parts[1], pkgName)
	}
	return result.String()
}

// formatNpmRootListing formats `ls -lt` lines such as
// "drwxrwxr-x 4 user user 4096 Dec 31 13:54 some-package".
func formatNpmRootListing(output string) string {
	var result strings.Builder
	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 9 {
			continue
		}
		fmt.Fprintf(&result, "  %s %s %s - %s\n", parts[5], parts[6], parts[7], parts[8])
	}
	return result.String()
}

func indentLines(output string) string {
	var result strings.Builder
	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		result.WriteString("  " + line + "\n")
	}
	return result.String()
}
