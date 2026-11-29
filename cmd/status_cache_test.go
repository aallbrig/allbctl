package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cacheFileContents returns the content of every file in dir.
func cacheFileContents(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	contents := make([]string, 0, len(entries))
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		contents = append(contents, string(content))
	}
	return contents
}

func TestGetMacGPUInfo_AsksSystemProfilerOncePerBoot(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	logFile := fakeScriptOnPath(t, "system_profiler", "cat <<'EOF'\n"+
		"Graphics/Displays:\n\n    Apple M1:\n\n      Chipset Model: Apple M1\n      Type: GPU\n"+
		"      Displays:\n        Color LCD:\n          Display Serial Number: EXAMPLE0SERIAL\n"+
		"EOF\n")

	for range 3 {
		// A new run of allbctl each time.
		updateAnswers = answerCacheIn(dir, clock, false)
		gpus := getMacGPUInfo(t.Context())
		if len(gpus) != 1 || gpus[0].Name != "Apple M1" || gpus[0].Vendor != gpuVendorApple {
			t.Fatalf("getMacGPUInfo() = %+v, want the one Apple M1", gpus)
		}
	}
	if got := countLinesOf(t, logFile); got != 1 {
		t.Errorf("system_profiler was run %d times in three runs, want once", got)
	}

	// Only what is displayed is kept, not system_profiler's report.
	for _, cached := range cacheFileContents(t, dir) {
		if strings.Contains(cached, "EXAMPLE0SERIAL") {
			t.Errorf("the cache holds the display's serial number:\n%s", cached)
		}
	}

	updateAnswers = answerCacheIn(dir, clock, true)
	getMacGPUInfo(t.Context())
	if got := countLinesOf(t, logFile); got != 2 {
		t.Errorf("system_profiler was run %d times, want 2: --refresh asks again", got)
	}
}

func TestGetMacAppVersion_IsRememberedUntilTheBundleChanges(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	app := filepath.Join(t.TempDir(), "Example Browser.app")
	plist := filepath.Join(app, "Contents", "Info.plist")
	writeTestFile(t, plist, "version 1")
	// The fake `defaults read <plist> <key>` prints the file's last word.
	logFile := fakeScriptOnPath(t, "defaults", "sed 's/.* //' \"$2\"\n")

	version := func() string {
		updateAnswers = answerCacheIn(dir, clock, false)
		return getMacAppVersion(t.Context(), app)
	}
	for range 2 {
		if got := version(); got != "1" {
			t.Fatalf("getMacAppVersion() = %q, want 1", got)
		}
	}
	if got := countLinesOf(t, logFile); got != 1 {
		t.Fatalf("defaults was run %d times in two runs, want once", got)
	}

	// An update replaces the bundle, and with it Info.plist.
	writeTestFile(t, plist, "the version is now 22")
	if got := version(); got != "22" {
		t.Errorf("getMacAppVersion() after an update = %q, want 22", got)
	}
}

func TestDetectDatabaseTools_DoesNotSearchForDatabaseFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	useUpdateAnswers(t, newTestClock())
	fakeScriptOnPath(t, "sqlite3", "echo '3.45.1 2024-01-30 16:01:20'\n")

	info := detectDatabaseTools(t.Context(), "sqlite3")
	if info == nil || extractDatabaseVersion("sqlite3", info.ClientVersion) != "3.45.1" {
		t.Fatalf("detectDatabaseTools() = %+v, want sqlite3 3.45.1", info)
	}
	if info.DatabaseFiles != nil {
		t.Errorf("DatabaseFiles = %v, want none: the status line does not show them", info.DatabaseFiles)
	}
	if detectDatabaseTools(t.Context(), "no-such-database") != nil || detectDatabaseTools(t.Context(), "redis") != nil {
		t.Error("detectDatabaseTools() reported a database that is unknown or not installed")
	}
}
