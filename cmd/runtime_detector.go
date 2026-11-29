package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// Runtime categories, used to group detected runtimes for display.
const (
	categoryLanguage       = "language"
	categoryVersionManager = "version-manager"
	categoryGaming         = "gaming"
)

const (
	flagVersion       = "--version"
	flagVersionSingle = "-version"
	argVersion        = "version"
	shellBash         = "bash"

	steamName      = "Steam"
	steamInstalled = "Steam (installed)"
)

// RuntimeInfo is a runtime that was found on this machine.
type RuntimeInfo struct {
	Name     string
	Version  string
	Category string
}

// RuntimeCheck is the command that prints a runtime's version, and the
// category the runtime is displayed under.
type RuntimeCheck struct {
	Command  []string
	Category string
}

// namedRuntimeCheck pairs a RuntimeCheck with the runtime's display name.
type namedRuntimeCheck struct {
	Name string
	RuntimeCheck
}

func languageCheck(name string, command ...string) namedRuntimeCheck {
	return namedRuntimeCheck{name, RuntimeCheck{command, categoryLanguage}}
}

func versionManagerCheck(name string, command ...string) namedRuntimeCheck {
	return namedRuntimeCheck{name, RuntimeCheck{command, categoryVersionManager}}
}

// getAllRuntimeChecks returns every runtime probe in display order.
func getAllRuntimeChecks() []namedRuntimeCheck {
	gaming := detectGamingPlatforms()
	checks := slices.Grow(standardRuntimeChecks(), len(gaming))
	for name, check := range gaming {
		checks = append(checks, namedRuntimeCheck{name, check})
	}
	return checks
}

// standardRuntimeChecks lists the language and version manager probes,
// which are the same on every operating system.
func standardRuntimeChecks() []namedRuntimeCheck {
	return []namedRuntimeCheck{
		// Programming Languages
		languageCheck("Python", "python3", flagVersion),
		languageCheck("Node.js", "node", flagVersion),
		languageCheck("Go", "go", argVersion),
		languageCheck("Java", "java", flagVersionSingle),
		languageCheck("Ruby", "ruby", flagVersion),
		languageCheck("Rust", "rustc", flagVersion),
		languageCheck("PHP", "php", flagVersion),
		languageCheck("Perl", "perl", flagVersion),
		languageCheck("R", "R", flagVersion),
		languageCheck("Scala", "scala", flagVersionSingle),
		languageCheck("Kotlin", "kotlin", flagVersionSingle),
		languageCheck("Swift", "swift", flagVersion),
		languageCheck("Elixir", "elixir", flagVersion),
		languageCheck("Erlang", "erl", flagVersionSingle),
		languageCheck("Haskell", "ghc", flagVersion),
		languageCheck("Lua", "lua", "-v"),
		languageCheck("Dart", "dart", flagVersion),
		languageCheck("Zig", "zig", argVersion),
		languageCheck("C#", "dotnet", flagVersion),

		// Version Managers. nvm and sdkman are shell functions, so they
		// have to be sourced before they can report a version.
		versionManagerCheck("nvm", shellBash, "-c", ". ~/.nvm/nvm.sh 2>/dev/null && nvm --version || echo ''"),
		versionManagerCheck("pyenv", "pyenv", flagVersion),
		versionManagerCheck("rbenv", "rbenv", flagVersion),
		versionManagerCheck("jenv", "jenv", flagVersion),
		versionManagerCheck("rustup", "rustup", flagVersion),
		versionManagerCheck("sdkman", shellBash, "-c", "source ~/.sdkman/bin/sdkman-init.sh 2>/dev/null && sdk version || echo ''"),
		versionManagerCheck("asdf", "asdf", flagVersion),
	}
}

// detectRuntimes probes every known runtime concurrently and returns the
// ones that are installed, in the order of getAllRuntimeChecks.
func detectRuntimes(ctx context.Context) []RuntimeInfo {
	checks := getAllRuntimeChecks()
	versions := make([]string, len(checks))

	var wg sync.WaitGroup
	for i, check := range checks {
		wg.Go(func() {
			versions[i] = checkRuntime(ctx, check.Command)
		})
	}
	wg.Wait()

	var runtimes []RuntimeInfo
	for i, check := range checks {
		if versions[i] != "" {
			runtimes = append(runtimes, RuntimeInfo{
				Name:     check.Name,
				Version:  versions[i],
				Category: check.Category,
			})
		}
	}

	return runtimes
}

// checkRuntime runs a version command and returns the first line it prints,
// or "" when the runtime is not installed or the command fails.
func checkRuntime(ctx context.Context, cmdArgs []string) string {
	if len(cmdArgs) == 0 {
		return ""
	}

	output, err := proc.CombinedOutput(ctx, cmdArgs[0], cmdArgs[1:]...)
	if err != nil {
		return ""
	}

	version := strings.TrimSpace(string(output))
	if version == "" {
		return ""
	}

	return parseVersion(version)
}

func parseVersion(output string) string {
	return firstLine(output)
}

func firstLine(s string) string {
	for i, c := range s {
		if c == '\n' || c == '\r' {
			return s[:i]
		}
	}
	return s
}

func formatRuntimesOutput(runtimes []RuntimeInfo) string {
	if len(runtimes) == 0 {
		return "No runtimes detected."
	}

	sections := []struct {
		title    string
		category string
	}{
		{"Languages", categoryLanguage},
		{"Version Managers", categoryVersionManager},
		{"Gaming Platforms", categoryGaming},
	}

	var output strings.Builder
	for _, section := range sections {
		block := formatRuntimeSection(section.title, section.category, runtimes)
		if block == "" {
			continue
		}
		output.WriteString(block)
		// Every section but the last is followed by a blank line.
		if section.category != categoryGaming {
			output.WriteString("\n")
		}
	}
	return output.String()
}

// formatRuntimeSection renders the runtimes of one category under a title,
// or "" when there are none.
func formatRuntimeSection(title, category string, runtimes []RuntimeInfo) string {
	var section strings.Builder
	for _, rt := range runtimes {
		if rt.Category == category {
			fmt.Fprintf(&section, "  %-15s %s\n", rt.Name+":", rt.Version)
		}
	}
	if section.Len() == 0 {
		return ""
	}
	return title + ":\n" + section.String()
}

func detectRuntimesInline() string {
	return detectRuntimesInlineContext(context.Background())
}

// detectRuntimesInlineContext is detectRuntimesInline bound to the caller's
// context, so a cancelled command stops waiting on version probes.
func detectRuntimesInlineContext(ctx context.Context) string {
	return formatRuntimesInline(detectRuntimes(ctx), func(name, version string) string {
		return formatVersionWithUpdateContext(ctx, name, version)
	})
}

// formatRuntimesInline renders the detected languages as a comma-separated
// list such as "Python (3.12.3), Go (1.25.5)". describeVersion decorates
// each bare version number, e.g. with an available update.
func formatRuntimesInline(runtimes []RuntimeInfo, describeVersion func(name, version string) string) string {
	var parts []string
	for _, rt := range runtimes {
		if rt.Category != categoryLanguage {
			continue
		}
		// Extract just the version number for cleaner display
		version := extractVersionNumber(rt.Version)
		if version == "" {
			parts = append(parts, rt.Name)
			continue
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", rt.Name, describeVersion(rt.Name, version)))
	}
	return strings.Join(parts, ", ")
}

func checkNvmInstalled() bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	return pathExists(filepath.Join(home, ".nvm"))
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// firstExistingPath returns the first of paths that exists, or "".
func firstExistingPath(paths ...string) string {
	for _, path := range paths {
		if pathExists(path) {
			return path
		}
	}
	return ""
}

// detectGamingPlatforms returns gaming platform checks based on the OS
func detectGamingPlatforms() map[string]RuntimeCheck {
	checks := make(map[string]RuntimeCheck)

	// Steam detection - cross-platform
	steamCmd := detectSteamCommand()
	if len(steamCmd) > 0 {
		checks[steamName] = RuntimeCheck{steamCmd, categoryGaming}
	}

	return checks
}

// detectSteamCommand returns the appropriate command to check Steam installation
func detectSteamCommand() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	switch runtime.GOOS {
	case osLinux:
		return steamCommandLinux(home)
	case osDarwin:
		return steamCommandDarwin(home)
	case osWindows:
		return steamCommandWindows()
	default:
		return nil
	}
}

// steamVersionScript prints Steam's version, falling back to a marker when
// the client will not report one.
func steamVersionScript(steam string) []string {
	return []string{shellBash, "-c", steam + " --version 2>/dev/null | head -1 || echo '" + steamInstalled + "'"}
}

func steamCommandLinux(home string) []string {
	// Try command-line first
	if exists("steam") {
		return steamVersionScript("steam")
	}

	// Check common Linux installation paths
	path := firstExistingPath(
		filepath.Join(home, ".steam", "steam.sh"),
		filepath.Join(home, ".local", "share", "Steam", "steam.sh"),
		"/usr/bin/steam",
		"/usr/games/steam",
	)
	if path == "" {
		return nil
	}
	return steamVersionScript(path)
}

func steamCommandDarwin(home string) []string {
	// Check for Steam.app on macOS
	appPath := firstExistingPath(
		"/Applications/Steam.app",
		filepath.Join(home, "Applications", "Steam.app"),
	)
	if appPath == "" {
		return nil
	}
	plistPath := filepath.Join(appPath, "Contents", "Info.plist")
	script := fmt.Sprintf("defaults read '%s' CFBundleShortVersionString 2>/dev/null || echo '%s'", plistPath, steamInstalled)
	return []string{shellBash, "-c", script}
}

func steamCommandWindows() []string {
	// Check Windows registry for Steam installation
	if exists("reg") {
		return []string{
			"cmd", "/c",
			`reg query "HKCU\Software\Valve\Steam" /v SteamPath >nul 2>&1 && echo ` + steamInstalled + ` || echo`,
		}
	}

	// Fallback: check Program Files
	path := firstExistingPath(
		`C:\Program Files (x86)\Steam\steam.exe`,
		`C:\Program Files\Steam\steam.exe`,
	)
	if path == "" {
		return nil
	}
	return []string{"cmd", "/c", "echo " + steamInstalled}
}
