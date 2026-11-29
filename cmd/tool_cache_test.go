package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeToolOnPath installs an executable called name as the only thing on
// PATH and returns the directory it is in.
func fakeToolOnPath(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("PATHEXT", ".BAT")
	fakeExecutable(t, dir, name, "version one")
	return dir
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	mustMkdirAll(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func countLinesOf(t *testing.T, file string) int {
	t.Helper()
	content, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(content), "\n")
}

// fakeScriptOnPath puts a shell script called name first on PATH. The
// script logs its arguments and then runs body.
func fakeScriptOnPath(t *testing.T, name, body string) (logFile string) {
	t.Helper()
	if runtime.GOOS == goosWindows {
		t.Skip("the fake tool is a shell script")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	logFile = filepath.Join(dir, "calls.log")
	fakeExecutable(t, dir, name, "#!/bin/sh\necho \"$*\" >> '"+logFile+"'\n"+body)
	return logFile
}

func versionQuestion(bin, state string) toolQuestion {
	return toolQuestion{Kind: answerKindToolOutput, Name: bin + " --version", Bin: bin, State: state, TTL: toolVersionTTL}
}

func TestCachedToolAnswer_AnUnchangedToolIsAskedOnce(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	fakeToolOnPath(t, "allbctl-fake-tool")
	var asked atomic.Int32
	ask := countingAsk(&asked, "1.2.3", nil)

	for range 3 {
		// A new answerCache each time: what a new run of allbctl sees.
		updateAnswers = answerCacheIn(dir, clock, false)
		got, err := cachedToolAnswer(t.Context(), versionQuestion("allbctl-fake-tool", ""), ask)
		if err != nil || got != "1.2.3" {
			t.Fatalf("cachedToolAnswer() = %q, %v; want 1.2.3", got, err)
		}
	}
	if asked.Load() != 1 {
		t.Errorf("the tool was asked %d times in three runs, want once", asked.Load())
	}
}

func TestCachedToolAnswer_IsAskedAgain(t *testing.T) {
	const tool = "allbctl-fake-tool"
	tests := []struct {
		name string
		// change is what happens between the two runs.
		change func(t *testing.T, toolDir string, clock *testClock) (state string, refresh bool)
	}{
		{"when the tool is replaced", func(t *testing.T, toolDir string, _ *testClock) (string, bool) {
			t.Helper()
			fakeExecutable(t, toolDir, tool, "version two, upgraded")
			return "", false
		}},
		{"when the state it reports on changes", func(*testing.T, string, *testClock) (string, bool) {
			return "another state", false
		}},
		{"when the answer is too old", func(_ *testing.T, _ string, clock *testClock) (string, bool) {
			clock.Advance(toolVersionTTL + time.Minute)
			return "", false
		}},
		{"with --refresh", func(*testing.T, string, *testClock) (string, bool) {
			return "", true
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := newTestClock()
			dir := useUpdateAnswers(t, clock)
			toolDir := fakeToolOnPath(t, tool)
			var asked atomic.Int32
			ask := countingAsk(&asked, "1.2.3", nil)

			if _, err := cachedToolAnswer(t.Context(), versionQuestion(tool, ""), ask); err != nil {
				t.Fatal(err)
			}
			state, refresh := tt.change(t, toolDir, clock)
			updateAnswers = answerCacheIn(dir, clock, refresh)
			if _, err := cachedToolAnswer(t.Context(), versionQuestion(tool, state), ask); err != nil {
				t.Fatal(err)
			}
			if asked.Load() != 2 {
				t.Errorf("the tool was asked %d times, want 2", asked.Load())
			}
		})
	}
}

func TestCachedToolAnswer_NeverCachesWhatCannotBeFingerprinted(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	root := t.TempDir()
	shims := filepath.Join(root, ".pyenv", shimDirectory)
	if err := os.MkdirAll(shims, 0o750); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shims)
	t.Setenv("PATHEXT", ".BAT")
	fakeExecutable(t, shims, "allbctl-fake-python", "a launcher that never changes")

	for _, bin := range []string{"allbctl-fake-python", "allbctl-not-installed"} {
		var asked atomic.Int32
		for range 2 {
			updateAnswers = answerCacheIn(dir, clock, false)
			if _, err := cachedToolAnswer(t.Context(), versionQuestion(bin, ""), countingAsk(&asked, "3.12.0", nil)); err != nil {
				t.Fatal(err)
			}
		}
		if asked.Load() != 2 {
			t.Errorf("%s was asked %d times in two runs, want every time", bin, asked.Load())
		}
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) != 0 {
		t.Errorf("the cache holds %d entries, want none", len(entries))
	}
}

func TestCachedToolAnswer_AFailureIsAskedAgainSooner(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	fakeToolOnPath(t, "allbctl-fake-tool")
	var asked atomic.Int32
	ask := countingAsk(&asked, "", errors.New("exit status 1"))
	question := versionQuestion("allbctl-fake-tool", "")
	const soon = 10 * time.Minute
	question.FailureTTL = soon

	run := func() {
		t.Helper()
		updateAnswers = answerCacheIn(dir, clock, false)
		if _, err := cachedToolAnswer(t.Context(), question, ask); err == nil {
			t.Fatal("the failure was turned into an answer")
		}
	}
	run()
	clock.Advance(soon - time.Minute)
	run()
	if asked.Load() != 1 {
		t.Fatalf("a failing tool was asked %d times within its failure TTL, want once", asked.Load())
	}
	clock.Advance(2 * time.Minute)
	run()
	if asked.Load() != 2 {
		t.Errorf("a failing tool was asked %d times after its failure TTL, want 2", asked.Load())
	}
}

func TestIsShim(t *testing.T) {
	tests := []struct {
		fingerprint string
		want        bool
	}{
		{filepath.FromSlash("/home/dev/.pyenv/shims/python3") + "|8|1700000000", true},
		{filepath.FromSlash("/home/dev/.asdf/shims/node") + "|8|1700000000", true},
		{filepath.FromSlash("/home/dev/.volta/bin/node") + "|8|1700000000", true},
		{filepath.FromSlash("/home/dev/.volta/tools/image/node/22.1.0/bin/node") + "|8|1700000000", false},
		{filepath.FromSlash("/usr/local/bin/python3") + "|8|1700000000", false},
		{filepath.FromSlash("/opt/shimsoft/bin/tool") + "|8|1700000000", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := isShim(tt.fingerprint); got != tt.want {
			t.Errorf("isShim(%q) = %v, want %v", tt.fingerprint, got, tt.want)
		}
	}
}

func TestFileState_ChangesWhenWhatItDescribesChanges(t *testing.T) {
	dir := t.TempDir()
	packages := filepath.Join(dir, "Cellar")
	if err := os.Mkdir(packages, 0o750); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(packages, old, old); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "Caskroom")

	before := fileState(packages, missing)
	if again := fileState(packages, missing); again != before {
		t.Errorf("fileState changed without a change: %q then %q", before, again)
	}
	if strings.Contains(before, dir) {
		t.Errorf("fileState %q carries the path it describes", before)
	}

	// Installing a package adds an entry, which updates the directory.
	if err := os.Mkdir(filepath.Join(packages, "jq"), 0o750); err != nil {
		t.Fatal(err)
	}
	afterInstall := fileState(packages, missing)
	if afterInstall == before {
		t.Error("fileState did not change when an entry was added to the directory")
	}

	if err := os.Mkdir(missing, 0o750); err != nil {
		t.Fatal(err)
	}
	if fileState(packages, missing) == afterInstall {
		t.Error("fileState did not change when a missing path appeared")
	}
}

func TestVersionPinFiles_FindsThePinsOfTheDirectoryAndItsParents(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	nested := filepath.Join(project, "internal", "tool")
	if err := os.MkdirAll(nested, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{filepath.Join(project, "go.mod"), filepath.Join(nested, ".nvmrc"), filepath.Join(project, "README.md")} {
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got := versionPinFiles(nested)
	for _, want := range []string{filepath.Join(nested, ".nvmrc"), filepath.Join(project, "go.mod")} {
		if !slices.Contains(got, want) {
			t.Errorf("versionPinFiles() = %v, lacks %s", got, want)
		}
	}
	if slices.Contains(got, filepath.Join(project, "README.md")) {
		t.Errorf("versionPinFiles() = %v, includes a file that pins nothing", got)
	}
	if len(versionPinFiles("")) != 0 {
		t.Error("versionPinFiles of an unknown directory found files")
	}
}

func TestVersionCommandState_FollowsTheWorkingDirectory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	plain, pinned := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(pinned, "go.mod"), []byte("module example.test/m\n\ntoolchain go1.99.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Chdir(plain)
	elsewhere := versionCommandState([]string{"go", "version"})
	t.Chdir(pinned)
	if versionCommandState([]string{"go", "version"}) == elsewhere {
		t.Error("the state of `go version` is the same in a directory whose go.mod pins a toolchain")
	}
}

func TestVersionCommandState_FollowsRustupsToolchains(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(t.TempDir())

	before := versionCommandState([]string{"rustc", "--version"})
	// `rustup update` rewrites the manifest of the toolchain it updated.
	writeTestFile(t,
		filepath.Join(home, ".rustup", "toolchains", "stable-x86_64-unknown-linux-gnu", "lib", "rustlib", "multirust-channel-manifest.toml"),
		"manifest-version = \"2\"\n")
	if versionCommandState([]string{"rustc", "--version"}) == before {
		t.Error("the state of `rustc --version` did not change when a toolchain was updated")
	}
}

func TestRedirectState_FollowsTheVariablesThatRedirectALauncher(t *testing.T) {
	env := map[string]string{}
	getenv := func(key string) string { return env[key] }

	before := redirectState(getenv)
	env["PATH"] = "/somewhere/else"
	if redirectState(getenv) != before {
		t.Error("redirectState changed with a variable that redirects nothing")
	}
	env["JAVA_HOME"] = "/opt/jdk-21"
	if redirectState(getenv) == before {
		t.Error("redirectState did not change with JAVA_HOME")
	}
}

func TestMemoized_RunsEveryCommandLineOncePerRun(t *testing.T) {
	var mu sync.Mutex
	ran := map[string]int{}
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		ran[strings.Join(append([]string{name}, args...), " ")]++
		return []byte("go version go1.99.0"), nil
	}

	ctx := withRunMemo(t.Context())
	if withRunMemo(ctx) != ctx {
		t.Error("withRunMemo replaced the memo of a context that already had one")
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			out, err := memoized(ctx, probeCombined, run, "go", []string{"version"})
			if err != nil || string(out) != "go version go1.99.0" {
				t.Errorf("memoized() = %q, %v", out, err)
			}
		})
	}
	wg.Wait()
	if _, err := memoized(ctx, probeCombined, run, "go", []string{"env", "GOPATH"}); err != nil {
		t.Fatal(err)
	}
	// Standard output alone is not the combined output.
	if _, err := memoized(ctx, probeStdout, run, "go", []string{"version"}); err != nil {
		t.Fatal(err)
	}

	if ran["go version"] != 2 || ran["go env GOPATH"] != 1 {
		t.Errorf("commands ran %v; want `go version` once per stream and `go env GOPATH` once", ran)
	}

	// Another run asks again, and so does a caller outside any run.
	for _, other := range []context.Context{withRunMemo(t.Context()), t.Context()} {
		if _, err := memoized(other, probeCombined, run, "go", []string{"version"}); err != nil {
			t.Fatal(err)
		}
	}
	if ran["go version"] != 4 {
		t.Errorf("`go version` ran %d times, want 4: the memo must not outlive its run", ran["go version"])
	}
}

func TestMemoized_CallersCannotChangeEachOthersAnswer(t *testing.T) {
	run := func(context.Context, string, ...string) ([]byte, error) { return []byte("1.2.3"), nil }
	ctx := withRunMemo(t.Context())

	first, err := memoized(ctx, probeStdout, run, "tool", nil)
	if err != nil {
		t.Fatal(err)
	}
	first[0] = 'X'
	second, err := memoized(ctx, probeStdout, run, "tool", nil)
	if err != nil || string(second) != "1.2.3" {
		t.Errorf("a second caller got %q, want the untouched 1.2.3", second)
	}
}

func TestMemoized_BoundsHowManyProbesRunAtOnce(t *testing.T) {
	ctx := withRunMemo(t.Context())
	var running, peak atomic.Int32
	run := func(context.Context, string, ...string) ([]byte, error) {
		now := running.Add(1)
		defer running.Add(-1)
		for {
			old := peak.Load()
			if now <= old || peak.CompareAndSwap(old, now) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		return nil, nil
	}

	var wg sync.WaitGroup
	for i := range 4 * probeSlots() {
		wg.Go(func() {
			if _, err := memoized(ctx, probeStdout, run, "tool", []string{strconv.Itoa(i)}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := int(peak.Load()); got > probeSlots() {
		t.Errorf("%d probes ran at the same time, want at most %d", got, probeSlots())
	}
}

func TestMemoized_ACancelledRunStartsNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(withRunMemo(t.Context()))
	memo, ok := ctx.Value(runMemoKey{}).(*runMemo)
	if !ok {
		t.Fatal("the context carries no memo")
	}
	// Every slot is taken, and the run is interrupted while waiting.
	for range cap(memo.slots) {
		memo.slots <- struct{}{}
	}
	cancel()

	ran := false
	_, err := memoized(ctx, probeStdout, func(context.Context, string, ...string) ([]byte, error) {
		ran = true
		return nil, nil
	}, "tool", nil)
	if err == nil || ran {
		t.Errorf("memoized() after cancellation: err = %v, ran = %v; want an error and no command", err, ran)
	}
}

func TestCachedVersionOutput_RunsAnUnchangedToolOnce(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	t.Chdir(t.TempDir())
	logFile := fakeScriptOnPath(t, "allbctl-fake-agent", "echo 'fake agent 1.2.3'; echo 'a warning' >&2\n")

	for range 3 {
		updateAnswers = answerCacheIn(dir, clock, false)
		// What the AI agents line shows of it.
		if got := extractAIAgentVersion("cursor", toolVersionOutput(t.Context(), "allbctl-fake-agent", versionFlag)); got != "1.2.3" {
			t.Fatalf("version = %q, want 1.2.3", got)
		}
	}
	if got := countLinesOf(t, logFile); got != 1 {
		t.Errorf("the tool was run %d times in three runs, want once", got)
	}
}

func TestCachedVersionOutput_AFailingToolHasNoVersionAndIsRetriedLater(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	t.Chdir(t.TempDir())
	logFile := fakeScriptOnPath(t, "allbctl-fake-agent", "echo 'cannot start' >&2; exit 3\n")

	for range 2 {
		updateAnswers = answerCacheIn(dir, clock, false)
		if got := toolVersionOutput(t.Context(), "allbctl-fake-agent", versionFlag); got != "" {
			t.Errorf("toolVersionOutput() of a failing tool = %q, want nothing", got)
		}
	}
	if got := countLinesOf(t, logFile); got != 1 {
		t.Errorf("the failing tool was run %d times in two runs, want once", got)
	}

	clock.Advance(failedAnswerTTL + 1)
	updateAnswers = answerCacheIn(dir, clock, false)
	toolVersionOutput(t.Context(), "allbctl-fake-agent", versionFlag)
	if got := countLinesOf(t, logFile); got != 2 {
		t.Errorf("the failing tool was run %d times after %v, want 2", got, failedAnswerTTL)
	}
}
