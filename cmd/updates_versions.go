package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// UpdateInfo holds information about available updates
type UpdateInfo struct {
	Current   string
	Available string
	IsLTS     bool
}

const (
	// versionCheckTimeout bounds one "what is the latest release" lookup.
	// The answer only decorates a version number, so it must never make a
	// command noticeably slower.
	versionCheckTimeout = 3 * time.Second

	nodeReleasesURL    = "https://nodejs.org/dist/index.json"
	pythonReleasesURL  = "https://endoflife.date/api/python.json"
	rubyReleasesURL    = "https://endoflife.date/api/ruby.json"
	goReleasesURL      = "https://go.dev/dl/?mode=json"
	githubLatestURLFmt = "https://api.github.com/repos/%s/releases/latest"
)

var versionCheckClient = &http.Client{Timeout: versionCheckTimeout}

// latestVersionFunc reports the newest release of a tool and whether that
// release is a long-term-support one.
type latestVersionFunc func(ctx context.Context) (latest string, isLTS bool, err error)

// latestVersionSources maps a lower-cased tool name to where its newest
// release is published. Tools without an entry are looked up as a GitHub
// "owner/repo" when their name is one; any other tool (GitHub Copilot CLI,
// which updates itself, for one) has no release feed and is never looked up.
var latestVersionSources = map[string]latestVersionFunc{
	"node.js": latestNodeLTS,
	"node":    latestNodeLTS,
	"python":  latestPython,
	"go":      latestGo,
	"ruby":    latestRuby,
	mgrNpm:    githubLatestRelease("npm/cli"),
	mgrPip:    githubLatestRelease("pypa/pip"),
	mgrOllama: githubLatestRelease("ollama/ollama"),
}

// checkVersionUpdate checks if a newer version is available for a tool.
// The newest upstream release comes from the update cache when it holds a
// fresh one (see cachedLatestRelease).
func checkVersionUpdate(ctx context.Context, name, current string) *UpdateInfo {
	update, err := lookupVersionUpdate(ctx, strings.ToLower(name), current)
	if err != nil {
		// Offline, rate-limited or an unexpected payload: show the current
		// version without an update hint rather than fail the command.
		telemetry.Logger.DebugContext(ctx, "version-check.failed", "tool", name, "error", err.Error())
		return nil
	}
	return update
}

// latestVersionSource returns where the newest release of a lower-cased
// tool name is published, or nil when there is nowhere to look.
func latestVersionSource(key string) latestVersionFunc {
	if source, ok := latestVersionSources[key]; ok {
		return source
	}
	if githubRepoRe.MatchString(key) {
		return githubLatestRelease(key)
	}
	return nil
}

// lookupVersionUpdate resolves the update for a lower-cased tool name. A
// nil result means "up to date or unknown".
func lookupVersionUpdate(ctx context.Context, key, current string) (*UpdateInfo, error) {
	if key == "java" {
		return checkJavaUpdate(current), nil
	}

	source := latestVersionSource(key)
	if source == nil {
		return nil, nil
	}
	latest, err := cachedLatestRelease(ctx, key, source)
	if err != nil {
		return nil, err
	}
	return newerVersion(current, latest.Version, latest.LTS), nil
}

// newerVersion returns an UpdateInfo when latest is newer than current.
func newerVersion(current, latest string, isLTS bool) *UpdateInfo {
	if latest == "" || compareVersions(latest, current) <= 0 {
		return nil
	}
	return &UpdateInfo{Current: current, Available: latest, IsLTS: isLTS}
}

// fetchJSON GETs url and decodes the JSON response body into target.
func fetchJSON(ctx context.Context, url string, target any) (err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("building request for %s: %w", url, err)
	}
	// GitHub rejects requests without a User-Agent.
	req.Header.Set("User-Agent", "allbctl")

	resp, err := versionCheckClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetching %s: %w", url, err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("closing response from %s: %w", url, closeErr)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fetching %s: unexpected status %s", url, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(target); err != nil {
		return fmt.Errorf("decoding %s: %w", url, err)
	}
	return nil
}

// nodeRelease is one entry of nodejs.org's release index. LTS is false for
// current releases and the codename string for LTS ones.
type nodeRelease struct {
	Version string `json:"version"`
	LTS     any    `json:"lts"`
}

func latestNodeLTS(ctx context.Context) (string, bool, error) {
	var releases []nodeRelease
	if err := fetchJSON(ctx, nodeReleasesURL, &releases); err != nil {
		return "", false, err
	}
	return pickNodeLTS(releases), true, nil
}

// pickNodeLTS returns the newest LTS version from an index ordered newest
// first, without the leading "v".
func pickNodeLTS(releases []nodeRelease) string {
	for _, release := range releases {
		if release.LTS != nil && release.LTS != false {
			return strings.TrimPrefix(release.Version, "v")
		}
	}
	return ""
}

// endOfLifeCycle is one release cycle from endoflife.date, newest first.
type endOfLifeCycle struct {
	Cycle  string `json:"cycle"`
	Latest string `json:"latest"`
	// LTS is false or, for LTS cycles, true or the date LTS began.
	LTS any `json:"lts"`
}

func latestPython(ctx context.Context) (string, bool, error) {
	var cycles []endOfLifeCycle
	if err := fetchJSON(ctx, pythonReleasesURL, &cycles); err != nil {
		return "", false, err
	}
	latest, isLTS := pickLatestCycle(cycles)
	return latest, isLTS, nil
}

func latestRuby(ctx context.Context) (string, bool, error) {
	var cycles []endOfLifeCycle
	if err := fetchJSON(ctx, rubyReleasesURL, &cycles); err != nil {
		return "", false, err
	}
	latest, _ := pickLatestCycle(cycles)
	return latest, false, nil
}

// pickLatestCycle returns the latest release of the newest cycle that has one.
func pickLatestCycle(cycles []endOfLifeCycle) (latest string, isLTS bool) {
	for _, cycle := range cycles {
		if cycle.Latest != "" {
			return cycle.Latest, cycle.LTS == true
		}
	}
	return "", false
}

// goRelease is one entry of go.dev's download index, newest first.
type goRelease struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
}

func latestGo(ctx context.Context) (string, bool, error) {
	var releases []goRelease
	if err := fetchJSON(ctx, goReleasesURL, &releases); err != nil {
		return "", false, err
	}
	return pickStableGo(releases), false, nil
}

// pickStableGo returns the newest stable version without the "go" prefix.
func pickStableGo(releases []goRelease) string {
	for _, release := range releases {
		if release.Stable {
			return strings.TrimPrefix(release.Version, "go")
		}
	}
	return ""
}

// javaLTSVersions lists Java LTS feature releases, newest first.
var javaLTSVersions = []string{"21", "17", "11", "8"}

// checkJavaUpdate checks for Java LTS updates
func checkJavaUpdate(current string) *UpdateInfo {
	currentMajor, _, _ := strings.Cut(current, ".")

	for _, lts := range javaLTSVersions {
		if compareVersions(lts, currentMajor) > 0 {
			return &UpdateInfo{Current: current, Available: lts, IsLTS: true}
		}
	}
	return nil
}

// githubRepoRe matches an "owner/repo" slug.
var githubRepoRe = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)

// githubLatestRelease reads the latest release tag of a GitHub repository.
func githubLatestRelease(repo string) latestVersionFunc {
	return func(ctx context.Context) (string, bool, error) {
		var release struct {
			TagName string `json:"tag_name"`
		}
		if err := fetchJSON(ctx, fmt.Sprintf(githubLatestURLFmt, repo), &release); err != nil {
			return "", false, err
		}
		return strings.TrimPrefix(release.TagName, "v"), false, nil
	}
}

// compareVersions compares two semantic version strings
// Returns: 1 if v1 > v2, -1 if v1 < v2, 0 if equal
func compareVersions(v1, v2 string) int {
	v1Parts := strings.Split(v1, ".")
	v2Parts := strings.Split(v2, ".")

	for i := range max(len(v1Parts), len(v2Parts)) {
		v1Part, v2Part := versionPart(v1Parts, i), versionPart(v2Parts, i)
		if v1Part > v2Part {
			return 1
		}
		if v1Part < v2Part {
			return -1
		}
	}
	return 0
}

// versionPart returns the i-th dotted component as a number. Missing and
// non-numeric components (such as "0-rc1") compare as 0.
func versionPart(parts []string, i int) int {
	if i >= len(parts) {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(parts[i]))
	if err != nil {
		return 0
	}
	return n
}

// formatVersionWithUpdate formats version string with update arrow if
// available. A cancelled ctx stops waiting on the lookup.
func formatVersionWithUpdate(ctx context.Context, name, current string) string {
	return formatUpdateArrow(current, checkVersionUpdate(ctx, name, current))
}

// formatUpdateArrow renders "current → available", flagging LTS releases.
func formatUpdateArrow(current string, update *UpdateInfo) string {
	if update == nil || update.Available == "" || update.Available == current {
		return current
	}
	if update.IsLTS {
		return fmt.Sprintf("%s → %s (LTS)", current, update.Available)
	}
	return fmt.Sprintf("%s → %s", current, update.Available)
}
