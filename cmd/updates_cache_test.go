package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// testClock is a clock tests move by hand.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock() *testClock {
	return &testClock{now: time.Date(2025, time.March, 1, 9, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// answerCacheIn returns a cache over dir as a new run of allbctl would open
// it: nothing is remembered in memory from an earlier one.
func answerCacheIn(dir string, clock *testClock, refresh bool) *answerCache {
	return newAnswerCache(
		func() (string, error) { return dir, nil },
		clock.Now,
		func() bool { return refresh },
	)
}

// useUpdateAnswers points the process-wide update cache at a directory of
// the test's own for the rest of the test.
func useUpdateAnswers(t *testing.T, clock *testClock) string {
	t.Helper()
	dir := t.TempDir()
	previous := updateAnswers
	t.Cleanup(func() { updateAnswers = previous })
	updateAnswers = answerCacheIn(dir, clock, false)
	return dir
}

// countingAsk answers with value and counts how often it was asked.
func countingAsk[T any](asked *atomic.Int32, value T, err error) func(context.Context) (T, error) {
	return func(context.Context) (T, error) {
		asked.Add(1)
		return value, err
	}
}

func outdatedQuery(version string) answerQuery {
	return answerQuery{Kind: answerKindOutdatedCount, Name: "brew", Version: version, TTL: outdatedCountTTL}
}

func TestCachedAnswer_SecondRunIsServedFromDisk(t *testing.T) {
	logs := captureDebugLogs(t)
	dir, clock := t.TempDir(), newTestClock()
	var asked atomic.Int32

	first, err := cachedAnswerFor(t.Context(), answerCacheIn(dir, clock, false), outdatedQuery("v1"), countingAsk(&asked, 3, nil))
	if err != nil || first != 3 {
		t.Fatalf("first run = %d, %v; want 3, nil", first, err)
	}

	clock.Advance(90 * time.Minute)
	second, err := cachedAnswerFor(t.Context(), answerCacheIn(dir, clock, false), outdatedQuery("v1"), countingAsk(&asked, 99, nil))
	if err != nil || second != 3 {
		t.Errorf("second run = %d, %v; want the cached 3, nil", second, err)
	}
	if got := asked.Load(); got != 1 {
		t.Errorf("the package manager was asked %d times, want once", got)
	}

	misses := debugRecords(t, logs, answerCacheMissMessage)
	if len(misses) != 1 || misses[0]["name"] != "brew" || misses[0]["kind"] != answerKindOutdatedCount {
		t.Errorf("miss records = %v, want one for the brew outdated count", misses)
	}
	hits := debugRecords(t, logs, answerCacheHitMessage)
	if len(hits) != 1 {
		t.Fatalf("hit records = %v, want exactly one", hits)
	}
	if age, ok := hits[0]["age_seconds"].(float64); !ok || age != (90*time.Minute).Seconds() {
		t.Errorf("the hit reports age_seconds = %v, want %v: staleness must be visible with --debug",
			hits[0]["age_seconds"], (90 * time.Minute).Seconds())
	}
}

func TestCachedAnswer_IsAskedAgain(t *testing.T) {
	tests := []struct {
		name string
		// between is what happens between the two runs.
		between       func(t *testing.T, dir string, clock *testClock)
		secondVersion string
		refresh       bool
		wantReason    string
	}{
		{
			name:          "once it is older than its TTL",
			between:       func(_ *testing.T, _ string, clock *testClock) { clock.Advance(outdatedCountTTL) },
			secondVersion: "v1",
			wantReason:    missExpired,
		},
		{
			name:          "when the clock was set back past the answer",
			between:       func(_ *testing.T, _ string, clock *testClock) { clock.Advance(-time.Minute) },
			secondVersion: "v1",
			wantReason:    missExpired,
		},
		{
			name:          "when the tool changed",
			between:       func(*testing.T, string, *testClock) {},
			secondVersion: "v2",
			wantReason:    missNotCached,
		},
		{
			name:          "with --refresh",
			between:       func(*testing.T, string, *testClock) {},
			secondVersion: "v1",
			refresh:       true,
			wantReason:    missRefreshRequested,
		},
		{
			name: "when the cache file is corrupt",
			between: func(t *testing.T, dir string, _ *testClock) {
				t.Helper()
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) != 1 {
					t.Fatalf("cache directory holds %v (error %v), want one entry", entries, err)
				}
				if err := os.WriteFile(filepath.Join(dir, entries[0].Name()), []byte(`{"version":"v1","da`), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			secondVersion: "v1",
			wantReason:    missNotCached,
		},
		{
			name: "when the cached value has another shape",
			between: func(t *testing.T, dir string, _ *testClock) {
				t.Helper()
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) != 1 {
					t.Fatalf("cache directory holds %v (error %v), want one entry", entries, err)
				}
				content := `{"version":"v1","data":{"checkedAt":"2025-03-01T09:00:00Z","value":"three","failure":""}}`
				if err := os.WriteFile(filepath.Join(dir, entries[0].Name()), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			secondVersion: "v1",
			wantReason:    missNotCached,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureDebugLogs(t)
			dir, clock := t.TempDir(), newTestClock()
			var asked atomic.Int32

			first := answerCacheIn(dir, clock, false)
			if _, err := cachedAnswerFor(t.Context(), first, outdatedQuery("v1"), countingAsk(&asked, 3, nil)); err != nil {
				t.Fatal(err)
			}
			tt.between(t, dir, clock)

			got, err := cachedAnswerFor(t.Context(), answerCacheIn(dir, clock, tt.refresh),
				outdatedQuery(tt.secondVersion), countingAsk(&asked, 5, nil))
			if err != nil || got != 5 {
				t.Errorf("second run = %d, %v; want the fresh 5, nil", got, err)
			}
			if asked.Load() != 2 {
				t.Errorf("asked %d times, want 2", asked.Load())
			}
			misses := debugRecords(t, logs, answerCacheMissMessage)
			if len(misses) != 2 || misses[1]["reason"] != tt.wantReason {
				t.Errorf("miss records = %v, want the second to give the reason %q", misses, tt.wantReason)
			}

			// The fresh answer replaced the old one.
			third, err := cachedAnswerFor(t.Context(), answerCacheIn(dir, clock, false),
				outdatedQuery(tt.secondVersion), countingAsk(&asked, 7, nil))
			if err != nil || third != 5 {
				t.Errorf("third run = %d, %v; want the cached 5, nil", third, err)
			}
		})
	}
}

func TestCachedAnswer_AFailureIsRememberedForAShortWhile(t *testing.T) {
	logs := captureDebugLogs(t)
	dir, clock := t.TempDir(), newTestClock()
	var asked atomic.Int32
	dead := errors.New("unexpected status 404 Not Found")
	query := answerQuery{Kind: answerKindLatestVersion, Name: "tool", Version: latestVersionFormat, TTL: latestVersionTTL}

	first := answerCacheIn(dir, clock, false)
	if _, err := cachedAnswerFor(t.Context(), first, query, countingAsk(&asked, latestRelease{}, dead)); !errors.Is(err, dead) {
		t.Fatalf("first run error = %v, want the failure itself", err)
	}

	clock.Advance(failedAnswerTTL - time.Minute)
	_, err := cachedAnswerFor(t.Context(), answerCacheIn(dir, clock, false), query,
		countingAsk(&asked, latestRelease{Version: "2.0.0"}, nil))
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("second run error = %v, want the remembered failure", err)
	}
	if asked.Load() != 1 {
		t.Errorf("a dead source was asked %d times within %s, want once", asked.Load(), failedAnswerTTL)
	}
	if hits := debugRecords(t, logs, answerCacheHitMessage); len(hits) != 1 || hits[0]["failed"] != true {
		t.Errorf("hit records = %v, want one marked as a remembered failure", hits)
	}

	// A failure is not held against the source for the full TTL.
	clock.Advance(2 * time.Minute)
	got, err := cachedAnswerFor(t.Context(), answerCacheIn(dir, clock, false), query,
		countingAsk(&asked, latestRelease{Version: "2.0.0"}, nil))
	if err != nil || got.Version != "2.0.0" {
		t.Errorf("after %s = %+v, %v; want the source asked again", failedAnswerTTL, got, err)
	}
}

func TestCachedAnswer_AnInterruptedCheckIsNotRemembered(t *testing.T) {
	dir, clock := t.TempDir(), newTestClock()
	var asked atomic.Int32

	ctx, cancel := context.WithCancel(t.Context())
	interrupted := func(ctx context.Context) (int, error) {
		asked.Add(1)
		cancel()
		return 0, ctx.Err()
	}
	if _, err := cachedAnswerFor(ctx, answerCacheIn(dir, clock, false), outdatedQuery("v1"), interrupted); err == nil {
		t.Fatal("the interrupted check reported no error")
	}

	got, err := cachedAnswerFor(t.Context(), answerCacheIn(dir, clock, false), outdatedQuery("v1"), countingAsk(&asked, 4, nil))
	if err != nil || got != 4 {
		t.Errorf("next run = %d, %v; want a fresh answer, not a remembered interruption", got, err)
	}
	if asked.Load() != 2 {
		t.Errorf("asked %d times, want 2", asked.Load())
	}
}

func TestCachedAnswer_ConcurrentCallersShareOneAsk(t *testing.T) {
	store := answerCacheIn(t.TempDir(), newTestClock(), false)
	var asked atomic.Int32
	release := make(chan struct{})
	slow := func(ctx context.Context) (int, error) {
		asked.Add(1)
		select {
		case <-release:
			return 6, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}

	const callers = 8
	results := make([]int, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			got, err := cachedAnswerFor(t.Context(), store, outdatedQuery("v1"), slow)
			if err != nil {
				t.Errorf("caller %d: %v", i, err)
			}
			results[i] = got
		})
	}
	close(release)
	wg.Wait()

	if asked.Load() != 1 {
		t.Errorf("asked %d times, want once for %d concurrent callers", asked.Load(), callers)
	}
	if slices.ContainsFunc(results, func(got int) bool { return got != 6 }) {
		t.Errorf("results = %v, want 6 for every caller", results)
	}
}

func TestCachedAnswer_WorksWithoutACacheDirectory(t *testing.T) {
	clock := newTestClock()
	// A file where the cache directory should be: it cannot be created.
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, dir := range []func() (string, error){
		func() (string, error) { return "", errors.New("no home directory") },
		func() (string, error) { return filepath.Join(blocker, "updates"), nil },
	} {
		store := newAnswerCache(dir, clock.Now, func() bool { return false })
		var asked atomic.Int32
		got, err := cachedAnswerFor(t.Context(), store, outdatedQuery("v1"), countingAsk(&asked, 2, nil))
		if err != nil || got != 2 || asked.Load() != 1 {
			t.Errorf("without a cache directory = %d, %v after %d asks; want 2, nil after one", got, err, asked.Load())
		}
	}
}

func TestAnswerCache_ForgetDropsTheAnswer(t *testing.T) {
	dir, clock := t.TempDir(), newTestClock()
	store := answerCacheIn(dir, clock, false)
	var asked atomic.Int32

	if _, err := cachedAnswerFor(t.Context(), store, outdatedQuery("v1"), countingAsk(&asked, 3, nil)); err != nil {
		t.Fatal(err)
	}
	store.forget(t.Context(), answerKindOutdatedCount, "brew")

	for _, run := range []*answerCache{store, answerCacheIn(dir, clock, false)} {
		got, err := cachedAnswerFor(t.Context(), run, outdatedQuery("v1"), countingAsk(&asked, 0, nil))
		if err != nil || got != 0 {
			t.Errorf("after forget = %d, %v; want the fresh 0, nil", got, err)
		}
	}
	if asked.Load() != 2 {
		// Once by the first run, once after forget; the last run reads the
		// answer the second one stored.
		t.Errorf("asked %d times, want 2", asked.Load())
	}
}

func TestUserUpdateCacheDir_IsUnderTheUserCacheDir(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", base)

	got, err := userUpdateCacheDir()
	if err != nil {
		t.Fatalf("userUpdateCacheDir() error: %v", err)
	}
	if want := filepath.Join(base, "allbctl", "updates"); got != want {
		t.Errorf("userUpdateCacheDir() = %q, want %q", got, want)
	}
}

func TestTestsNeverUseTheRealCacheDirectory(t *testing.T) {
	dir, err := userUpdateCacheDir()
	if err != nil {
		t.Fatalf("userUpdateCacheDir() error: %v", err)
	}
	if !strings.HasPrefix(dir, os.TempDir()) && !strings.Contains(dir, "allbctl-cmd-test-") {
		t.Errorf("tests would cache update checks in %q, outside the test's temporary directory", dir)
	}
}

// fakeExecutable writes an executable called name into dir and returns the
// name to look it up by.
func fakeExecutable(t *testing.T, dir, name, content string) string {
	t.Helper()
	file := name
	if runtime.GOOS == goosWindows {
		file += ".bat"
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestExecutableFingerprint_ChangesWithTheTool(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("PATHEXT", ".BAT")

	if got := executableFingerprint("allbctl-fake-manager"); got != "" {
		t.Errorf("fingerprint of a missing tool = %q, want empty", got)
	}

	name := fakeExecutable(t, dir, "allbctl-fake-manager", "version one")
	before := executableFingerprint(name)
	if before == "" {
		t.Fatal("fingerprint of an installed tool is empty")
	}
	if again := executableFingerprint(name); again != before {
		t.Errorf("fingerprint changed without the tool changing: %q then %q", before, again)
	}

	fakeExecutable(t, dir, "allbctl-fake-manager", "version two, upgraded")
	if after := executableFingerprint(name); after == before {
		t.Errorf("fingerprint %q did not change when the tool was replaced", after)
	}
}

func TestLookupVersionUpdate_ReleaseIsCachedButComparedEveryRun(t *testing.T) {
	clock := newTestClock()
	useUpdateAnswers(t, clock)
	var asked atomic.Int32
	const tool = "allbctl-test-tool"
	latestVersionSources[tool] = func(context.Context) (string, bool, error) {
		asked.Add(1)
		return "2.1.0", true, nil
	}
	t.Cleanup(func() { delete(latestVersionSources, tool) })

	update, err := lookupVersionUpdate(t.Context(), tool, "2.0.0")
	if err != nil || update == nil || update.Available != "2.1.0" || !update.IsLTS {
		t.Fatalf("lookupVersionUpdate(2.0.0) = %+v, %v; want an LTS update to 2.1.0", update, err)
	}

	// The tool is upgraded: the cached release is still right, and the
	// answer follows the installed version.
	update, err = lookupVersionUpdate(t.Context(), tool, "2.1.0")
	if err != nil || update != nil {
		t.Errorf("lookupVersionUpdate(2.1.0) = %+v, %v; want no update", update, err)
	}
	if asked.Load() != 1 {
		t.Errorf("the release feed was asked %d times, want once", asked.Load())
	}
}

func TestCachedPackageUpdates_UnknownManagerIsNeitherAskedNorCached(t *testing.T) {
	dir := useUpdateAnswers(t, newTestClock())

	if count, err := cachedPackageUpdates(t.Context(), "unknown-manager"); err != nil || count != 0 {
		t.Errorf("cachedPackageUpdates(unknown-manager) = %d, %v; want 0, nil", count, err)
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) != 0 {
		t.Errorf("cache directory holds %d entries, want none", len(entries))
	}
}

func TestCachedPackageUpdates_ServesTheCountUntilTheManagerIsUpdated(t *testing.T) {
	clock := newTestClock()
	useUpdateAnswers(t, clock)
	var asked atomic.Int32
	const manager = mgrGem // has no update check of its own to displace
	if _, taken := packageUpdateChecks[manager]; taken {
		t.Fatalf("%s now has an update check; pick another manager for this test", manager)
	}
	packageUpdateChecks[manager] = func(context.Context) (int, error) {
		return int(asked.Add(1)), nil
	}
	t.Cleanup(func() { delete(packageUpdateChecks, manager) })

	for range 3 {
		if got := availableUpdateCount(t.Context(), manager); got != 1 {
			t.Errorf("availableUpdateCount() = %d, want the cached 1", got)
		}
	}
	if got := freshUpdateCount(t.Context(), manager); got != 2 {
		t.Errorf("freshUpdateCount() = %d, want 2: `allbctl update` asks the manager itself", got)
	}

	updateAnswers.forget(t.Context(), answerKindOutdatedCount, manager)
	if got := availableUpdateCount(t.Context(), manager); got != 3 {
		t.Errorf("availableUpdateCount() after the manager was updated = %d, want a fresh 3", got)
	}
}

func TestOutdatedChecksUseTheCheapForm(t *testing.T) {
	for _, want := range []string{"HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1"} {
		if !slices.Contains(brewOutdatedEnv, want) {
			t.Errorf("brew outdated runs without %s", want)
		}
	}
	if !slices.Equal(brewOutdatedArgs, []string{"outdated", "--quiet"}) {
		t.Errorf("brew arguments = %v, want outdated --quiet", brewOutdatedArgs)
	}

	pip := strings.Join(pipOutdatedArgs, " ")
	for _, want := range []string{"list --outdated --format=json", "--disable-pip-version-check", "--timeout 5", "--retries 1"} {
		if !strings.Contains(pip, want) {
			t.Errorf("pip arguments %q lack %q", pip, want)
		}
	}
}

func TestBrewUpdateCheck_RunsBrewQuietlyWithoutAutoUpdate(t *testing.T) {
	if runtime.GOOS == goosWindows {
		t.Skip("Homebrew does not run on Windows; the fake is a shell script")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	// The fake prints one "outdated package" per expectation it finds met.
	fakeExecutable(t, dir, mgrBrew, `#!/bin/sh
[ "$*" = "outdated --quiet" ] && echo args-ok
[ "$HOMEBREW_NO_AUTO_UPDATE" = 1 ] && echo no-auto-update
[ "$HOMEBREW_NO_ANALYTICS" = 1 ] && echo no-analytics
exit 0
`)

	count, err := brewUpdateCheck(t.Context())
	if err != nil {
		t.Fatalf("brewUpdateCheck() error: %v", err)
	}
	if count != 3 {
		t.Errorf("brewUpdateCheck() counted %d lines, want 3: the arguments and both variables as expected", count)
	}
}
