package cmd

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aallbrig/allbctl/pkg/output"
)

// sampleStateHost is a machine whose tools are installed under prefix, with
// the given environment.
func sampleStateHost(home, prefix string, env map[string]string) packageStateHost {
	return packageStateHost{
		home:      home,
		getenv:    func(key string) string { return env[key] },
		listening: func(string) bool { return false },
		executable: func(name string) (string, string) {
			found := filepath.Join(prefix, "bin", name)
			return found, found
		},
	}
}

func TestPackageStatePatterns(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home", "dev")
	prefix := filepath.Join(root, "opt", "tools")
	data := filepath.Join(root, "data")
	host := sampleStateHost(home, prefix, map[string]string{
		"CARGO_HOME":   filepath.Join(data, "cargo"),
		"VAGRANT_HOME": filepath.Join(data, "vagrant"),
	})

	tests := []struct {
		manager string
		want    []string
	}{
		{mgrBrew, []string{filepath.Join(prefix, "Cellar"), filepath.Join(prefix, "Caskroom"), filepath.Join(prefix, "opt")}},
		{mgrNpm, []string{
			filepath.Join(prefix, "lib", "node_modules"),
			filepath.Join(prefix, "lib", "node_modules", "@*"),
			filepath.Join(home, ".npmrc"),
		}},
		{mgrPip, []string{
			filepath.Join(prefix, "lib", "python3*", "site-packages"),
			filepath.Join(home, ".local", "lib", "python3*", "site-packages"),
		}},
		{mgrPipx, []string{filepath.Join(home, ".local", "pipx", "venvs")}},
		{mgrGem, []string{
			filepath.Join(prefix, "lib", "ruby", "gems", "*", "specifications"),
			filepath.Join(home, ".gem", "ruby", "*", "specifications"),
		}},
		{mgrCargo, []string{filepath.Join(data, "cargo", ".crates.toml")}},
		{mgrVagrant, []string{filepath.Join(data, "vagrant", "boxes")}},
		{mgrVBoxManage, []string{filepath.Join(home, ".config", "VirtualBox", "VirtualBox.xml")}},
		{mgrScoop, []string{filepath.Join(home, "scoop", "apps")}},
	}
	if runtime.GOOS != goosWindows {
		// The Linux package databases are at fixed paths.
		tests = append(tests, []struct {
			manager string
			want    []string
		}{
			{mgrDpkg, []string{"/var/lib/dpkg/status"}},
			{mgrApt, []string{"/var/lib/apt/extended_states", "/var/lib/dpkg/status"}},
			{mgrPacman, []string{"/var/lib/pacman/local"}},
		}...)
	}
	for _, tt := range tests {
		got := packageStatePatterns(tt.manager, tt.manager, host)
		for _, want := range tt.want {
			if !slices.Contains(got, want) {
				t.Errorf("packageStatePatterns(%s) = %v, lacks %s", tt.manager, got, want)
			}
		}
	}

	// Nothing cheap says what winget has installed, and ollama's models
	// are only listed by its server.
	for _, manager := range []string{mgrWinget, mgrOllama, "not-a-manager"} {
		if got := packageStatePatterns(manager, manager, host); len(got) != 0 {
			t.Errorf("packageStatePatterns(%s) = %v, want none", manager, got)
		}
	}
}

func TestPackageStatePatterns_NeverLookRelativeToTheWorkingDirectory(t *testing.T) {
	// A machine with nothing set, nothing installed and no known home.
	host := packageStateHost{
		getenv:     func(string) string { return "" },
		executable: func(string) (string, string) { return "", "" },
	}
	for _, pm := range packageManagers {
		for _, pattern := range packageStatePatterns(pm.name, pm.binary(), host) {
			if !filepath.IsAbs(pattern) {
				t.Errorf("%s: pattern %q is relative to the working directory", pm.name, pattern)
			}
		}
	}
}

func TestPackageStateHost_PrefixesFollowTheLink(t *testing.T) {
	host := packageStateHost{executable: func(string) (string, string) {
		return filepath.Join("opt", "homebrew", "bin", "pip3"),
			filepath.Join("opt", "homebrew", "Cellar", "python", "3.13.1", "bin", "pip3")
	}}
	want := []string{filepath.Join("opt", "homebrew"), filepath.Join("opt", "homebrew", "Cellar", "python", "3.13.1")}
	if got := host.prefixes("pip3"); !slices.Equal(got, want) {
		t.Errorf("prefixes() = %v, want %v", got, want)
	}

	host.executable = func(string) (string, string) { return "", "" }
	if got := host.prefixes("pip3"); len(got) != 0 {
		t.Errorf("prefixes() of a tool that is not installed = %v, want none", got)
	}
}

// fakeCargo puts a shell script called cargo on PATH that lists the crates
// named in a file, one "name v1.0.0:" block each, and logs every call.
func fakeCargo(t *testing.T) (cratesFile, logFile string) {
	t.Helper()
	if runtime.GOOS == goosWindows {
		t.Skip("the fake cargo is a shell script")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	cratesFile, logFile = filepath.Join(dir, "crates"), filepath.Join(dir, "calls.log")
	fakeExecutable(t, dir, mgrCargo, "#!/bin/sh\n"+
		"echo \"$*\" >> '"+logFile+"'\n"+
		"[ -f '"+cratesFile+"' ] || { echo 'error: no registry' >&2; exit 101; }\n"+
		"cat '"+cratesFile+"'\n")
	return cratesFile, logFile
}

func TestPackageCount_IsServedUntilSomethingIsInstalled(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	cratesFile, logFile := fakeCargo(t)
	home := t.TempDir()
	host := sampleStateHost(home, t.TempDir(), map[string]string{})
	crates := filepath.Join(home, ".cargo", ".crates.toml")

	count := func() int {
		t.Helper()
		// A new run of allbctl each time.
		updateAnswers = answerCacheIn(dir, clock, false)
		return packageCountOn(t.Context(), mgrCargo, host)
	}
	install := func(listing string) {
		t.Helper()
		writeTestFile(t, cratesFile, listing)
		writeTestFile(t, crates, listing)
	}

	install("ripgrep v14.1.0:\n    rg\n")
	for range 3 {
		if got := count(); got != 1 {
			t.Fatalf("count = %d, want the 1 crate cargo listed", got)
		}
	}
	if got := countLinesOf(t, logFile); got != 1 {
		t.Fatalf("cargo was run %d times in three runs, want once", got)
	}

	// `cargo install` rewrites .crates.toml: the count is asked for again.
	install("ripgrep v14.1.0:\n    rg\nfd-find v10.2.0:\n    fd\n")
	if got := count(); got != 2 {
		t.Errorf("count after installing a crate = %d, want 2", got)
	}
	if got := countLinesOf(t, logFile); got != 2 {
		t.Errorf("cargo was run %d times, want 2", got)
	}

	// Whatever the fingerprint says, the count is not kept forever.
	clock.Advance(packageCountTTL + time.Minute)
	count()
	if got := countLinesOf(t, logFile); got != 3 {
		t.Errorf("cargo was run %d times after %v, want 3", got, packageCountTTL)
	}
}

func TestPackageCount_WithoutAFingerprintIsOnlyKeptBriefly(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	cratesFile, logFile := fakeCargo(t)
	writeTestFile(t, cratesFile, "ripgrep v14.1.0:\n    rg\n")
	// No .crates.toml anywhere: nothing says whether crates were installed.
	host := sampleStateHost(t.TempDir(), t.TempDir(), map[string]string{})

	count := func() {
		t.Helper()
		updateAnswers = answerCacheIn(dir, clock, false)
		if got := packageCountOn(t.Context(), mgrCargo, host); got != 1 {
			t.Errorf("count = %d, want 1", got)
		}
	}
	count()
	clock.Advance(unfingerprintedTTL - time.Minute)
	count()
	if got := countLinesOf(t, logFile); got != 1 {
		t.Fatalf("cargo was run %d times within %v, want once", got, unfingerprintedTTL)
	}
	clock.Advance(2 * time.Minute)
	count()
	if got := countLinesOf(t, logFile); got != 2 {
		t.Errorf("cargo was run %d times after %v, want 2", got, unfingerprintedTTL)
	}
}

func TestPackageCount_AFailedListingCountsNothingAndIsRetriedSoon(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	cratesFile, logFile := fakeCargo(t) // no crates file yet: the fake fails
	host := sampleStateHost(t.TempDir(), t.TempDir(), map[string]string{})

	count := func() int {
		updateAnswers = answerCacheIn(dir, clock, false)
		return packageCountOn(t.Context(), mgrCargo, host)
	}
	if got := count(); got != 0 {
		t.Errorf("count of a failing manager = %d, want 0", got)
	}
	count()
	if got := countLinesOf(t, logFile); got != 1 {
		t.Errorf("a failing cargo was run %d times in two runs, want once", got)
	}

	writeTestFile(t, cratesFile, "ripgrep v14.1.0:\n    rg\n")
	clock.Advance(unfingerprintedTTL + time.Minute)
	if got := count(); got != 1 {
		t.Errorf("count once cargo works again = %d, want 1", got)
	}
}

func TestPackageCount_ManagersThatAreAskedEveryTime(t *testing.T) {
	for manager := range uncachedPackageCounts {
		if _, known := findPackageManager(manager); !known {
			t.Errorf("uncachedPackageCounts names %q, which is not a package manager", manager)
		}
	}
	if !uncachedPackageCounts[mgrGo] {
		t.Error("go's binaries would be counted from the cache instead of the directory")
	}
	if got := packageCountOn(t.Context(), "not-a-manager", sampleStateHost("", "", nil)); got != 0 {
		t.Errorf("count of an unknown manager = %d, want 0", got)
	}
}

// sampleNpmTree is `npm list -g --depth=0` output with three packages.
const sampleNpmTree = "/usr/local/lib\n├── corepack@0.29.4\n├── @scope/tool@2.0.0\n└── npm@10.9.0\n"

func TestSummarizePackageManager_UsesTheCountWhenThereIsOne(t *testing.T) {
	probes := packageProbes{
		list: func(context.Context, string) string {
			t.Error("the listing was asked for although the count is known")
			return ""
		},
		updates: func(context.Context, string) int { return 2 },
		count:   func(context.Context, string) int { return 7 },
	}
	got := summarizePackageManager(t.Context(), mgrNpm, probes)
	if want := (PackageResult{Manager: mgrNpm, Count: 7, UpdateCount: 2}); got != want {
		t.Errorf("summarizePackageManager() = %+v, want %+v", got, want)
	}

	probes.count = func(context.Context, string) int { return 0 }
	got = summarizePackageManager(t.Context(), mgrNpm, probes)
	if want := (PackageResult{Manager: mgrNpm}); got != want {
		t.Errorf("with nothing installed: %+v, want %+v (no updates either)", got, want)
	}
}

func TestGatherPackageCounts_MatchesTheListingBasedDocument(t *testing.T) {
	listing := sampleNpmTree
	installed := func(manager string) bool { return manager == mgrNpm }
	fromListing := packageProbes{
		list:    func(context.Context, string) string { return strings.TrimSpace(listing) },
		updates: func(context.Context, string) int { return 1 },
	}
	fromCount := fromListing
	fromCount.count = func(context.Context, string) int { return 3 }
	managers := []string{mgrNpm, mgrGem}

	want := packagesData(gatherPackageReports(t.Context(), managers, installed, fromListing), false)
	got := packagesData(gatherPackageCounts(t.Context(), managers, installed, fromCount), false)
	if len(got.Managers) != len(want.Managers) {
		t.Fatalf("documents list %d and %d managers", len(got.Managers), len(want.Managers))
	}
	for i := range want.Managers {
		if !samePackageSource(got.Managers[i], want.Managers[i]) {
			t.Errorf("%s: counted = %+v, listed = %+v; want the same document", managers[i], got.Managers[i], want.Managers[i])
		}
	}
	if got.Managers[0].PackageCount != 3 || got.Managers[0].UpdatesAvailable != 1 {
		t.Errorf("npm = %+v, want 3 packages and 1 update", got.Managers[0])
	}
}

func samePackageSource(a, b output.PackageSource) bool {
	return a.Name == b.Name && a.Installed == b.Installed && a.Unit == b.Unit &&
		a.QueryCommand == b.QueryCommand && a.PackageCount == b.PackageCount &&
		a.UpdatesAvailable == b.UpdatesAvailable && len(a.Listing) == 0 && len(b.Listing) == 0
}
