package cmd

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// Package manager names, as printed and as accepted by
// `status list-packages <manager>` and `update --managers`.
const (
	mgrDpkg       = "dpkg"
	mgrRpm        = "rpm"
	mgrApt        = "apt"
	mgrSnap       = "snap"
	mgrFlatpak    = "flatpak"
	mgrDnf        = "dnf"
	mgrYum        = "yum"
	mgrPacman     = "pacman"
	mgrBrew       = "brew"
	mgrChoco      = "choco"
	mgrWinget     = "winget"
	mgrScoop      = "scoop"
	mgrNpm        = "npm"
	mgrPip        = "pip"
	mgrPipx       = "pipx"
	mgrGem        = "gem"
	mgrCargo      = "cargo"
	mgrGo         = "go"
	mgrOllama     = "ollama"
	mgrVagrant    = "vagrant"
	mgrVBoxManage = "vboxmanage"
)

const (
	binPip3 = "pip3"

	// argList is the subcommand most package managers list packages with.
	argList = "list"

	unitPackages = "packages"
	unitModels   = "models"
	unitVMs      = "VMs"

	// packageListTimeout bounds one package-listing command. Listing every
	// installed package (brew, winget, npm) routinely takes longer than
	// proc.DefaultTimeout on a well-used machine.
	packageListTimeout = 30 * time.Second

	errorRunningPrefix = "Error running"
)

// packageManager describes how to detect one package manager, list what it
// has installed and count the entries in that listing.
type packageManager struct {
	name string
	// goos restricts auto-detection to one operating system; empty means all.
	goos string
	// binaries are the executables that provide the manager, preferred
	// first. Empty means a single executable named like the manager.
	binaries []string
	// args are passed to the binary to list installed packages.
	args []string
	// display overrides the "Command:" line shown to the user.
	display string
	// list overrides running binary+args, for managers that need more than
	// one command.
	list func(ctx context.Context) string
	// count returns the number of packages in the listing's lines.
	// nil counts every line.
	count func(lines []string) int
	// unit is the noun printed after the count; empty means "packages".
	unit string
}

// packageManagers is the registry of supported package managers, in the
// order they are detected and printed.
var packageManagers = []packageManager{
	// System package managers
	{name: mgrDpkg, goos: goosLinux, args: []string{"--get-selections"}, count: countDpkgSelections},
	{name: mgrRpm, goos: goosLinux, args: []string{"-qa"}},
	// Only manually installed packages, not auto-installed dependencies.
	{name: mgrApt, goos: goosLinux, binaries: []string{"apt-mark"}, args: []string{"showmanual"}},
	{name: mgrSnap, goos: goosLinux, args: []string{argList, "--color=never"}, count: skipHeaderLines(1)},
	{
		name: mgrFlatpak, goos: goosLinux,
		args:  []string{argList, "--app", "--columns=name,application"},
		count: countFlatpakApps,
	},
	{
		name: mgrDnf, goos: goosLinux,
		args:    []string{"repoquery", "--userinstalled", "--qf", "%{name}"},
		display: "dnf repoquery --userinstalled --qf '%{name}'",
		count:   countNonEmptyLines,
	},
	{name: mgrYum, goos: goosLinux, args: []string{"history", "userinstalled"}, count: countNonEmptyLines},
	// Explicitly installed packages, not dependencies.
	{name: mgrPacman, goos: goosLinux, args: []string{"-Qe"}, count: countNonEmptyLines},
	{
		// Top-level formulae and casks only.
		name: mgrBrew, goos: goosDarwin,
		display: "brew leaves && brew list --cask",
		list: func(ctx context.Context) string {
			return runCmd(ctx, mgrBrew, "leaves") + "\n" + runCmd(ctx, mgrBrew, argList, "--cask")
		},
		count: countNonEmptyLines,
	},
	{name: mgrChoco, goos: goosWindows, args: []string{argList}, count: countChocoPackages},
	{
		// --accept-source-agreements keeps winget from prompting.
		name: mgrWinget, goos: goosWindows,
		args:    []string{argList, "--accept-source-agreements"},
		display: "winget list",
		count:   skipHeaderLines(2),
	},
	{name: mgrScoop, goos: goosWindows, args: []string{argList}, count: skipHeaderLines(2)},

	// Programming runtime package managers (cross-platform), global installs only.
	{name: mgrNpm, args: []string{argList, "-g", "--depth=0"}, count: countNpmTopLevel},
	{name: mgrPip, binaries: []string{binPip3, "pip"}, args: []string{argList, "--format=columns"}, count: countPipPackages},
	{name: mgrPipx, args: []string{argList}, count: countPipxPackages},
	{name: mgrGem, args: []string{argList, "--local"}, count: countNonEmptyLines},
	{name: mgrCargo, args: []string{"install", "--list"}, count: countCargoCrates},
	{
		// Go has no install list; the binaries in GOPATH/bin are the closest thing.
		name:    mgrGo,
		display: "ls -1 $(go env GOPATH)/bin",
		list:    listGoBinaries,
	},
	{name: mgrOllama, args: []string{argList}, count: skipHeaderLines(1), unit: unitModels},
	{name: mgrVagrant, args: []string{"box", argList}, count: countNonEmptyLines, unit: unitVMs},
	{name: mgrVBoxManage, binaries: []string{"VBoxManage"}, args: []string{argList, "vms"}, count: countNonEmptyLines, unit: unitVMs},
}

// findPackageManager looks a manager up by name.
func findPackageManager(name string) (packageManager, bool) {
	for _, pm := range packageManagers {
		if pm.name == name {
			return pm, true
		}
	}
	return packageManager{}, false
}

func (pm packageManager) candidates() []string {
	if len(pm.binaries) == 0 {
		return []string{pm.name}
	}
	return pm.binaries
}

// binary returns the executable to run: the first candidate on PATH, or
// the last one when none is installed.
func (pm packageManager) binary() string {
	candidates := pm.candidates()
	for _, bin := range candidates {
		if exists(bin) {
			return bin
		}
	}
	return candidates[len(candidates)-1]
}

func (pm packageManager) installed() bool {
	return slices.ContainsFunc(pm.candidates(), exists)
}

// queryCommand is the human-readable command shown on the "Command:" line.
func (pm packageManager) queryCommand() string {
	if pm.display != "" {
		return pm.display
	}
	return strings.Join(append([]string{pm.binary()}, pm.args...), " ")
}

func (pm packageManager) packages(ctx context.Context) string {
	if pm.list != nil {
		return pm.list(ctx)
	}
	return runCmd(ctx, pm.binary(), pm.args...)
}

// detectPackageManagers returns the names of the registry entries that apply
// to goos and whose binary satisfies installed, in registry order.
func detectPackageManagers(goos string, installed func(packageManager) bool) []string {
	var managers []string
	for _, pm := range packageManagers {
		if pm.goos != "" && pm.goos != goos {
			continue
		}
		if installed(pm) {
			managers = append(managers, pm.name)
		}
	}
	return managers
}

// getDetectedPackageManagers returns a list of all detected package managers
func getDetectedPackageManagers() []string {
	return detectPackageManagers(runtime.GOOS, packageManager.installed)
}

func getCommandForManager(manager string) string {
	if pm, ok := findPackageManager(manager); ok {
		return pm.binary()
	}
	return manager
}

func getQueryCommand(manager string) string {
	if pm, ok := findPackageManager(manager); ok {
		return pm.queryCommand()
	}
	return ""
}

func exists(cmd string) bool {
	return proc.Exists(cmd)
}

// getPackages returns the trimmed listing of what manager has installed, or
// "" for an unknown manager. A failed command yields an "Error running ..."
// message in place of the listing.
func getPackages(ctx context.Context, manager string) string {
	pm, ok := findPackageManager(manager)
	if !ok {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, packageListTimeout)
	defer cancel()
	return strings.TrimSpace(pm.packages(ctx))
}

// runCmd runs a command and returns its combined output, or an
// "Error running ..." message when it fails.
func runCmd(ctx context.Context, name string, args ...string) string {
	output, err := probeCombinedOutput(ctx, name, args...)
	if err != nil {
		return formatCommandError(strings.Join(append([]string{name}, args...), " "), err)
	}
	return string(output)
}

func formatCommandError(command string, err error) string {
	return errorRunningPrefix + " " + command + ": " + err.Error()
}

// listGoBinaries lists the executables `go install` has placed in GOPATH/bin,
// one per line.
func listGoBinaries(ctx context.Context) string {
	gopath, err := goPath(ctx)
	if err != nil {
		return formatCommandError("go env GOPATH", err)
	}
	dirs := filepath.SplitList(gopath)
	if len(dirs) == 0 {
		return ""
	}
	entries, err := os.ReadDir(filepath.Join(dirs[0], "bin"))
	if err != nil {
		// No bin directory simply means nothing has been installed yet.
		return ""
	}
	return joinFileNames(entries)
}

// goPath asks go where GOPATH is. The answer only changes with go itself,
// the GOPATH variable and go's own configuration file, so it is remembered
// until one of them does.
func goPath(ctx context.Context) (string, error) {
	state := []string{digest(os.Getenv("GOPATH")), digest(os.Getenv("GOENV"))}
	if configDir, err := os.UserConfigDir(); err == nil {
		state = append(state, fileState(filepath.Join(configDir, "go", "env")))
	}
	question := toolQuestion{
		Kind:  answerKindToolOutput,
		Name:  probeStdout + " go env GOPATH",
		Bin:   "go",
		State: strings.Join(state, "|"),
		TTL:   toolVersionTTL,
	}
	return cachedToolAnswer(ctx, question, func(ctx context.Context) (string, error) {
		return probeOutputString(ctx, "go", "env", "GOPATH")
	})
}

func joinFileNames(entries []os.DirEntry) string {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return strings.Join(names, "\n")
}

// packageUnit is the noun used when printing a manager's count.
func packageUnit(manager string) string {
	if pm, ok := findPackageManager(manager); ok && pm.unit != "" {
		return pm.unit
	}
	return unitPackages
}

// countPackages counts the packages in a listing produced by getPackages.
func countPackages(manager string, output string) int {
	if strings.HasPrefix(output, errorRunningPrefix) {
		return 0
	}

	output = strings.TrimSpace(output)
	if output == "" {
		return 0
	}

	lines := strings.Split(output, "\n")
	if pm, ok := findPackageManager(manager); ok && pm.count != nil {
		return pm.count(lines)
	}
	// One package per line.
	return len(lines)
}

// countLines counts the lines for which keep returns true. Lines are
// trimmed before keep sees them.
func countLines(lines []string, keep func(line string) bool) int {
	count := 0
	for _, line := range lines {
		if keep(strings.TrimSpace(line)) {
			count++
		}
	}
	return count
}

func countNonEmptyLines(lines []string) int {
	return countLines(lines, func(line string) bool { return line != "" })
}

// skipHeaderLines returns a counter that ignores the first n lines (column
// headers and separators) and counts the non-empty lines after them.
func skipHeaderLines(n int) func(lines []string) int {
	return func(lines []string) int {
		if len(lines) <= n {
			return 0
		}
		return countNonEmptyLines(lines[n:])
	}
}

// countDpkgSelections counts the `dpkg --get-selections` rows whose state
// is "install" ("package-name	install"), leaving out packages that are
// selected for removal ("deinstall", "purge") or on hold.
func countDpkgSelections(lines []string) int {
	return countLines(lines, func(line string) bool {
		fields := strings.Fields(line)
		return len(fields) == 2 && fields[1] == "install"
	})
}

func countFlatpakApps(lines []string) int {
	return countLines(lines, func(line string) bool {
		return line != "" && !strings.HasPrefix(line, "Name")
	})
}

// npmTreeBranches are the markers npm draws in front of a top-level entry
// of its tree: box-drawing characters where the terminal can show them,
// ASCII otherwise (Windows consoles, non-UTF-8 locales).
var npmTreeBranches = []string{"├──", "└──", "+--", "`--"}

// countNpmTopLevel counts the top-level entries of npm's tree output, in
// either of the forms npm draws it:
//
//	/path/to/lib            C:\path\to\npm
//	├── package@version     +-- package@version
//	└── package@version     `-- package@version
//
// An empty tree ("└── (empty)") holds no package.
func countNpmTopLevel(lines []string) int {
	return countLines(lines, func(line string) bool {
		for _, branch := range npmTreeBranches {
			if entry, found := strings.CutPrefix(line, branch); found {
				return strings.TrimSpace(entry) != "(empty)"
			}
		}
		return false
	})
}

// countPipPackages subtracts the two header lines of `pip list`.
func countPipPackages(lines []string) int {
	return max(len(lines)-2, 0)
}

// countPipxPackages counts `pipx list` rows of the form "package <name> ...".
func countPipxPackages(lines []string) int {
	return countLines(lines, func(line string) bool { return strings.HasPrefix(line, "package ") })
}

// countCargoCrates counts the crates in `cargo install --list`, which
// prints one unindented "name v1.2.3:" line per crate (with the path or
// repository it was built from in parentheses, when it is not from the
// registry) followed by an indented line for each binary it installed:
//
//	ripgrep v14.1.0:
//	    rg
//	cargo-edit v0.12.2 (https://example.test/cargo-edit#0123abcd):
//	    cargo-add
//	    cargo-rm
func countCargoCrates(lines []string) int {
	count := 0
	for _, line := range lines {
		line = strings.TrimRight(line, " \t\r")
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		if strings.HasSuffix(line, ":") {
			count++
		}
	}
	return count
}

// countChocoPackages counts "name version" rows, skipping choco's
// "Chocolatey v2.x" banner, any heading ending in a colon and the
// "N packages installed" footer.
func countChocoPackages(lines []string) int {
	return countLines(lines, func(line string) bool {
		if line == "" || strings.HasPrefix(line, "Chocolatey v") || strings.Contains(line, "packages installed") {
			return false
		}
		return strings.Contains(line, " ") && !strings.HasSuffix(line, ":")
	})
}
