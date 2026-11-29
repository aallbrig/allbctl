package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// Browser display names.
const (
	browserChrome   = "Chrome"
	browserChromium = "Chromium"
	browserFirefox  = "Firefox"
	browserSafari   = "Safari"
	browserBrave    = "Brave"
	browserEdge     = "Edge"
	browserOpera    = "Opera"
	browserVivaldi  = "Vivaldi"
)

// browserVersionInstalled stands in for the version of a browser that is
// present but whose version could not be read.
const browserVersionInstalled = "installed"

// browserVersionRegex is used to extract version numbers from browser output
var browserVersionRegex = regexp.MustCompile(`\d+\.\d+[\d.]*`)

// BrowserInfo holds browser information
type BrowserInfo struct {
	Name    string
	Version string
}

// linuxBrowserSource is one way a browser can be installed on Linux: either
// an executable on PATH or a Flatpak application.
type linuxBrowserSource struct {
	Name      string
	Command   string
	FlatpakID string
}

// linuxBrowsers lists, per browser family, the sources to try in order; the
// first source that reports a version wins.
var linuxBrowsers = [][]linuxBrowserSource{
	{
		{Name: browserChrome, Command: "google-chrome"},
		{Name: browserChromium, Command: "chromium"},
		{Name: browserChromium, Command: "chromium-browser"},
		{Name: browserChromium, FlatpakID: "org.chromium.Chromium"},
	},
	{
		{Name: browserFirefox, Command: "firefox"},
		{Name: browserFirefox, FlatpakID: "org.mozilla.firefox"},
	},
	{
		{Name: browserBrave, Command: "brave-browser"},
		{Name: browserBrave, Command: "brave"},
		{Name: browserBrave, FlatpakID: "com.brave.Browser"},
	},
	{
		{Name: browserEdge, Command: "microsoft-edge"},
		{Name: browserEdge, Command: "microsoft-edge-stable"},
		{Name: browserEdge, FlatpakID: "com.microsoft.Edge"},
	},
	{
		{Name: browserOpera, Command: "opera"},
		{Name: browserOpera, FlatpakID: "com.opera.Opera"},
	},
	{
		{Name: browserVivaldi, Command: "vivaldi"},
		{Name: browserVivaldi, FlatpakID: "com.vivaldi.Vivaldi"},
	},
}

// browserLocation names a browser and the paths it may be installed at.
type browserLocation struct {
	Name  string
	Paths []string
}

// macBrowsers lists the application bundles checked on macOS, in display order.
var macBrowsers = []browserLocation{
	{Name: browserChrome, Paths: []string{"/Applications/Google Chrome.app"}},
	{Name: browserFirefox, Paths: []string{"/Applications/Firefox.app"}},
	{Name: browserSafari, Paths: []string{"/Applications/Safari.app"}},
	{Name: browserBrave, Paths: []string{"/Applications/Brave Browser.app"}},
	{Name: browserEdge, Paths: []string{"/Applications/Microsoft Edge.app"}},
	{Name: browserOpera, Paths: []string{"/Applications/Opera.app"}},
	{Name: browserVivaldi, Paths: []string{"/Applications/Vivaldi.app"}},
}

// windowsBrowsers lists the executables checked on Windows, in display order.
func windowsBrowsers() []browserLocation {
	programFiles := `C:\Program Files`
	programFilesX86 := `C:\Program Files (x86)`
	// inBoth returns the path under Program Files, then Program Files (x86).
	inBoth := func(elem ...string) []string {
		return []string{
			filepath.Join(append([]string{programFiles}, elem...)...),
			filepath.Join(append([]string{programFilesX86}, elem...)...),
		}
	}

	edge := inBoth("Microsoft", "Edge", "Application", "msedge.exe")
	return []browserLocation{
		{Name: browserChrome, Paths: inBoth("Google", "Chrome", "Application", "chrome.exe")},
		{Name: browserFirefox, Paths: inBoth("Mozilla Firefox", "firefox.exe")},
		// Edge ships as a 32-bit install, so look in (x86) first.
		{Name: browserEdge, Paths: []string{edge[1], edge[0]}},
		{Name: browserBrave, Paths: inBoth("BraveSoftware", "Brave-Browser", "Application", "brave.exe")},
		{Name: browserOpera, Paths: inBoth("Opera", "launcher.exe")},
		{Name: browserVivaldi, Paths: inBoth("Vivaldi", "Application", "vivaldi.exe")},
	}
}

// detectBrowsers detects installed web browsers and their versions
func detectBrowsers(ctx context.Context) []BrowserInfo {
	switch runtime.GOOS {
	case goosLinux:
		return detectLinuxBrowsers(ctx)
	case goosDarwin:
		return detectInstalledBrowsers(ctx, macBrowsers, getMacAppVersion)
	case goosWindows:
		return detectInstalledBrowsers(ctx, windowsBrowsers(), func(_ context.Context, browserPath string) string {
			return getWindowsBrowserVersion(browserPath)
		})
	}
	return nil
}

// probeBrowsers runs probe for every candidate concurrently,
// statusProbeWorkers at a time, and returns the browsers that were found in
// the order of candidates. probe returns nil for a browser that is absent.
func probeBrowsers[T any](ctx context.Context, candidates []T, probe func(ctx context.Context, candidate T) *BrowserInfo) []BrowserInfo {
	var browsers []BrowserInfo
	for _, found := range mapConcurrently(ctx, statusProbeWorkers, candidates, probe) {
		if found != nil {
			browsers = append(browsers, *found)
		}
	}
	return browsers
}

// detectLinuxBrowsers detects browsers on Linux. The sources of one browser
// family are tried in order; the families are probed concurrently.
func detectLinuxBrowsers(ctx context.Context) []BrowserInfo {
	return probeBrowsers(ctx, linuxBrowsers, func(ctx context.Context, sources []linuxBrowserSource) *BrowserInfo {
		for _, source := range sources {
			if version := linuxBrowserVersion(ctx, source); version != "" {
				return &BrowserInfo{Name: source.Name, Version: version}
			}
		}
		return nil
	})
}

// linuxBrowserVersion asks one browser source for its version.
func linuxBrowserVersion(ctx context.Context, source linuxBrowserSource) string {
	if source.FlatpakID != "" {
		return getFlatpakBrowserVersion(ctx, source.FlatpakID)
	}
	return getBrowserVersion(ctx, source.Command, versionFlag)
}

// detectInstalledBrowsers reports each browser whose first existing path is
// found on disk, reading its version with getVersion. The browsers are
// probed concurrently and reported in the order of locations.
func detectInstalledBrowsers(
	ctx context.Context, locations []browserLocation, getVersion func(ctx context.Context, path string) string,
) []BrowserInfo {
	return probeBrowsers(ctx, locations, func(ctx context.Context, location browserLocation) *BrowserInfo {
		for _, path := range location.Paths {
			if _, err := os.Stat(path); err != nil {
				continue
			}
			version := getVersion(ctx, path)
			if version == "" {
				version = browserVersionInstalled
			}
			return &BrowserInfo{Name: location.Name, Version: version}
		}
		return nil
	})
}

// getBrowserVersion gets browser version using command line
func getBrowserVersion(ctx context.Context, command string, args ...string) string {
	output, err := cachedVersionOutput(ctx, command, args...)
	if err != nil {
		return ""
	}
	return parseBrowserVersion(string(output))
}

// getFlatpakBrowserVersion gets browser version from Flatpak
func getFlatpakBrowserVersion(ctx context.Context, appID string) string {
	// Not cached: the version is that of the application, which changes
	// without flatpak itself changing.
	output, err := probeCombinedOutput(ctx, "flatpak", "run", appID, versionFlag)
	if err != nil {
		return ""
	}
	return parseBrowserVersion(string(output))
}

// browserNameWords are the words of a browser's name that may precede the
// version in its --version output.
var browserNameWords = map[string]bool{
	"google": true, "chrome": true, "chromium": true, "mozilla": true, "firefox": true,
	"brave": true, "microsoft": true, "edge": true, "opera": true, "vivaldi": true,
}

// browserNoisePrefixes start lines that browsers print before their version.
var browserNoisePrefixes = []string{"gtk-message:", "warning:", "error:"}

// isBrowserNoiseLine reports whether line is a toolkit warning or message
// rather than the browser's version line.
func isBrowserNoiseLine(line string) bool {
	lower := strings.ToLower(line)
	for _, prefix := range browserNoisePrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

// browserVersionInFields returns the first version found in the words of a
// line, skipping the browser's own name.
func browserVersionInFields(fields []string) string {
	for i, field := range fields {
		fieldLower := strings.ToLower(field)
		if browserNameWords[fieldLower] {
			continue
		}

		// A "version" label is followed by the version itself.
		if fieldLower == versionWord && i+1 < len(fields) {
			if version := browserVersionRegex.FindString(fields[i+1]); version != "" {
				return version
			}
		}

		if version := browserVersionRegex.FindString(field); version != "" {
			return version
		}
	}
	return ""
}

// parseBrowserVersion extracts version number from browser output
//
// Common patterns:
//
//	"Google Chrome 120.0.6099.109"
//	"Chromium 120.0.6099.109"
//	"Mozilla Firefox 121.0"
//	"Brave 1.61.109 Chromium: 120.0.6099.109"
//
// Multi-line with warnings:
//
//	"Gtk-Message: ...\nChromium 143.0.7499.169"
func parseBrowserVersion(output string) string {
	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || isBrowserNoiseLine(line) {
			continue
		}
		if version := browserVersionInFields(strings.Fields(line)); version != "" {
			return version
		}
	}
	return ""
}

// macAppVersionTTL is how long the version of an application bundle is
// served from the cache while its Info.plist is unchanged.
const macAppVersionTTL = 24 * time.Hour

const answerKindMacAppVersion = "mac-app-version"

// getMacAppVersion gets version from macOS app bundle. An update replaces
// the bundle's Info.plist, so the version is remembered until that changes.
func getMacAppVersion(ctx context.Context, appPath string) string {
	plistPath := filepath.Join(appPath, "Contents", "Info.plist")
	question := toolQuestion{
		Kind:  answerKindMacAppVersion,
		Name:  appPath,
		Bin:   "defaults",
		State: fileState(plistPath),
		TTL:   macAppVersionTTL,
	}
	version, err := cachedToolAnswer(ctx, question, func(ctx context.Context) (string, error) {
		return readMacAppVersion(ctx, plistPath), nil
	})
	if err != nil {
		return ""
	}
	return version
}

// readMacAppVersion asks `defaults` for the version recorded in plistPath.
func readMacAppVersion(ctx context.Context, plistPath string) string {
	for _, key := range []string{"CFBundleShortVersionString", "CFBundleVersion"} {
		if version, err := proc.OutputString(ctx, "defaults", "read", plistPath, key); err == nil {
			return version
		}
	}
	return ""
}

// isVersionString checks if a string looks like a version number
func isVersionString(s string) bool {
	if s == "" {
		return false
	}
	// Check if it starts with a digit and contains a dot
	return s[0] >= '0' && s[0] <= '9' && strings.Contains(s, ".")
}

// storesVersionAsDirectory reports whether the browser keeps a directory
// named after its version next to its executable (Chrome and Edge do).
func storesVersionAsDirectory(browserPath string) bool {
	return strings.Contains(browserPath, filepath.Join("Google", "Chrome")) ||
		strings.Contains(browserPath, filepath.Join("Microsoft", "Edge"))
}

// highestVersion returns the highest of the names that look like version
// numbers, comparing their components as numbers ("120.0.6099.109" is
// higher than "120.0.6099.71"), or "" when none does.
func highestVersion(names []string) string {
	highest := ""
	for _, name := range names {
		if isVersionString(name) && (highest == "" || compareVersions(name, highest) > 0) {
			highest = name
		}
	}
	return highest
}

// getWindowsBrowserVersion gets browser version on Windows: the highest
// version-named directory next to the executable. An update leaves the
// previous version's directory in place, so there can be several.
func getWindowsBrowserVersion(browserPath string) string {
	if !storesVersionAsDirectory(browserPath) {
		return ""
	}
	entries, err := os.ReadDir(filepath.Dir(browserPath))
	if err != nil {
		return ""
	}

	var directories []string
	for _, entry := range entries {
		if entry.IsDir() {
			directories = append(directories, entry.Name())
		}
	}
	return highestVersion(directories)
}

// formatBrowsers renders the detected browsers as one indented line, or ""
// when there are none.
func formatBrowsers(browsers []BrowserInfo) string {
	if len(browsers) == 0 {
		return ""
	}

	tools := make([]toolVersion, 0, len(browsers))
	for _, browser := range browsers {
		version := browser.Version
		if version == browserVersionInstalled {
			version = ""
		}
		tools = append(tools, toolVersion{Label: browser.Name, Version: version})
	}
	return fmt.Sprintf("  %s\n", joinToolVersions(tools))
}

// formatBrowsersSection renders the "Browsers:" block of the status output
// with its trailing blank line, or "" when no browser was detected.
func formatBrowsersSection(browsers []BrowserInfo) string {
	if len(browsers) == 0 {
		return ""
	}
	return "Browsers:\n" + formatBrowsers(browsers) + "\n"
}
