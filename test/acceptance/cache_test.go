//go:build acceptance

package acceptance

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// debugRecordCount counts the --debug records on stderr with the given
// message and cache kind.
func debugRecordCount(stderr, message, kind string) int {
	count := 0
	for line := range strings.SplitSeq(stderr, "\n") {
		if strings.Contains(line, `"msg":"`+message+`"`) && strings.Contains(line, `"kind":"`+kind+`"`) {
			count++
		}
	}
	return count
}

// linesMentioning returns the lines of text that contain word.
func linesMentioning(text, word string) []string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.Contains(line, word) {
			lines = append(lines, line)
		}
	}
	return lines
}

// TestSecondStatusRunIsServedFromTheCache runs the whole of `allbctl status`
// twice in one throwaway HOME, with a fake npm and kubectl as the only
// tools. The first run asks them; the second is told the same by the cache
// and starts almost nothing; --refresh asks again. What is printed about
// the tools is the same every time.
func TestSecondStatusRunIsServedFromTheCache(t *testing.T) {
	home := throwawayHome(t)
	logFile := filepath.Join(home, "fake-tools.log")
	env := []string{
		"PATH=" + fakeTools(t, "npm", "kubectl"),
		fakeToolLogEnv + "=" + logFile,
	}
	toolRuns := func() []string {
		t.Helper()
		logged, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatalf("the fake tools were not run: %v", err)
		}
		return strings.Split(strings.TrimSpace(string(logged)), "\n")
	}
	status := func(args ...string) result {
		t.Helper()
		res := runIn(t, home, env, append([]string{"status", "--debug"}, args...)...)
		if res.exitCode != 0 {
			t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
		}
		return res
	}
	cachedKinds := []string{"tool-output", "package-count"}

	first := status()
	firstRuns := toolRuns()
	if len(linesMentioning(first.stdout, "npm")) == 0 {
		t.Fatalf("the report does not mention npm:\n%s", first.stdout)
	}
	for _, kind := range cachedKinds {
		if debugRecordCount(first.stderr, "update-cache.miss", kind) == 0 {
			t.Errorf("the first run logged no cache miss of kind %s:\n%s", kind, first.stderr)
		}
		if got := debugRecordCount(first.stderr, "update-cache.hit", kind); got != 0 {
			t.Errorf("the first run logged %d cache hits of kind %s in an empty HOME", got, kind)
		}
	}

	second := status()
	secondRuns := toolRuns()[len(firstRuns):]
	for _, kind := range cachedKinds {
		if debugRecordCount(second.stderr, "update-cache.hit", kind) == 0 {
			t.Errorf("the second run logged no cache hit of kind %s:\n%s", kind, second.stderr)
		}
		if got := debugRecordCount(second.stderr, "update-cache.miss", kind); got != 0 {
			t.Errorf("the second run logged %d cache misses of kind %s", got, kind)
		}
	}
	if asked := linesMentioning(strings.Join(secondRuns, "\n"), "npm "); len(asked) != 0 {
		t.Errorf("the second run asked npm again: %q", asked)
	}
	if len(secondRuns)*2 >= len(firstRuns) {
		t.Errorf("the second run started %d tools, the first %d; want far fewer:\n%q", len(secondRuns), len(firstRuns), secondRuns)
	}
	for _, tool := range []string{"npm", "kubectl"} {
		if got, want := linesMentioning(second.stdout, tool), linesMentioning(first.stdout, tool); !slices.Equal(got, want) {
			t.Errorf("served from the cache, the report says about %s:\n%q\nwant what it said uncached:\n%q", tool, got, want)
		}
	}

	refreshed := status("--refresh")
	refreshedRuns := toolRuns()[len(firstRuns)+len(secondRuns):]
	if len(refreshedRuns) != len(firstRuns) {
		t.Errorf("--refresh started %d tools, want the %d of a run with nothing cached", len(refreshedRuns), len(firstRuns))
	}
	if got := debugRecordCount(refreshed.stderr, "update-cache.hit", "tool-output"); got != 0 {
		t.Errorf("--refresh was served %d tool versions from the cache", got)
	}

	// Everything was cached under $XDG_CACHE_HOME of the throwaway HOME.
	if entries, err := os.ReadDir(filepath.Join(home, ".cache", "allbctl", "updates")); err != nil || len(entries) == 0 {
		t.Errorf("no cached answers under the throwaway HOME: %v", err)
	}
}

// TestStatusJSONIsTheSameFromTheCache: the JSON document of a second run,
// served from the cache, describes the tools exactly as the first did.
func TestStatusJSONIsTheSameFromTheCache(t *testing.T) {
	home := throwawayHome(t)
	env := []string{
		"PATH=" + fakeTools(t, "npm", "kubectl"),
		fakeToolLogEnv + "=" + filepath.Join(home, "fake-tools.log"),
	}
	document := func() string {
		t.Helper()
		res := runIn(t, home, env, "status", "--output", "json")
		if res.exitCode != 0 {
			t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
		}
		return res.stdout
	}

	// The sections about tools; the others report live figures.
	about := func(doc string) []string {
		return slices.Concat(linesMentioning(doc, "npm"), linesMentioning(doc, "kubectl"),
			linesMentioning(doc, `"packageCount"`), linesMentioning(doc, `"version"`))
	}
	first, second := about(document()), about(document())
	if len(first) == 0 {
		t.Fatal("the document does not mention the fake tools")
	}
	if !slices.Equal(first, second) {
		t.Errorf("the cached document differs from the uncached one:\n%q\n%q", first, second)
	}
}
