package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Manager keys: the identifier a manager is looked up by, which is also the
// name passed to the update checker.
const (
	managerApt        = "apt"
	managerFlatpak    = "flatpak"
	managerSnap       = "snap"
	managerDnf        = "dnf"
	managerYum        = "yum"
	managerPacman     = "pacman"
	managerBrew       = "brew"
	managerChoco      = "choco"
	managerWinget     = "winget"
	managerNpm        = "npm"
	managerPip        = "pip"
	managerPipx       = "pipx"
	managerGem        = "gem"
	managerCargo      = "cargo"
	managerGo         = "go"
	managerVBoxManage = "vboxmanage"

	managerNvm    = "nvm"
	managerPyenv  = "pyenv"
	managerRbenv  = "rbenv"
	managerJenv   = "jenv"
	managerRustup = "rustup"
	managerAsdf   = "asdf"
	managerSdkman = "sdkman"
)

// Executables that are not named after the manager they provide.
const (
	binBash = "bash"
)

const (
	nvmVersionScript    = ". ~/.nvm/nvm.sh 2>/dev/null && nvm --version || echo ''"
	sdkmanVersionScript = "source ~/.sdkman/bin/sdkman-init.sh 2>/dev/null && sdk version || echo ''"
)

// managerSpec describes how one package or version manager is detected and
// how its version is queried.
type managerSpec struct {
	// Key identifies the manager for version extraction and update checks.
	Key string
	// Label is the name shown to the user.
	Label string
	// Bins are the executables that provide the manager, preferred first.
	Bins []string
	// Args are passed to the chosen executable to print its version.
	Args []string
	// Present overrides the PATH lookup of Bins when detecting the manager.
	Present func() bool
}

// installed reports whether the manager is available on this machine.
func (s managerSpec) installed() bool {
	if s.Present != nil {
		return s.Present()
	}
	return s.executable() != ""
}

// executable returns the first of Bins found on PATH, or "".
func (s managerSpec) executable() string {
	for _, bin := range s.Bins {
		if exists(bin) {
			return bin
		}
	}
	return ""
}

// cliManager is a manager whose key, label and executable share one name and
// that prints its version for --version.
func cliManager(name string) managerSpec {
	return managerSpec{Key: name, Label: name, Bins: []string{name}, Args: []string{versionFlag}}
}

// System package managers, per operating system.
var systemManagerSpecs = map[string][]managerSpec{
	goosLinux: {
		{Key: managerApt, Label: managerApt, Bins: []string{"apt-get"}, Args: []string{versionFlag}},
		cliManager(managerFlatpak),
		cliManager(managerSnap),
		cliManager(managerDnf),
		cliManager(managerYum),
		cliManager(managerPacman),
	},
	goosDarwin: {
		{Key: managerBrew, Label: "homebrew", Bins: []string{managerBrew}, Args: []string{versionFlag}},
	},
	goosWindows: {
		{Key: managerChoco, Label: "chocolatey", Bins: []string{managerChoco}, Args: []string{versionFlag}},
		cliManager(managerWinget),
	},
}

// Programming runtime package managers.
var runtimeManagerSpecs = []managerSpec{
	cliManager(managerNpm),
	{Key: managerPip, Label: managerPip, Bins: []string{binPip3, managerPip}, Args: []string{versionFlag}},
	cliManager(managerPipx),
	cliManager(managerGem),
	cliManager(managerCargo),
	{Key: managerGo, Label: managerGo, Bins: []string{managerGo}, Args: []string{versionWord}},
}

// Infrastructure package managers.
var infrastructureManagerSpecs = []managerSpec{
	{Key: managerVBoxManage, Label: "VBoxManage", Bins: []string{"VBoxManage"}, Args: []string{versionFlag}},
}

// Language version managers.
var versionManagerSpecs = []managerSpec{
	{
		Key: managerNvm, Label: managerNvm,
		Bins: []string{binBash}, Args: []string{"-c", nvmVersionScript},
		Present: checkNvmInstalled,
	},
	cliManager(managerPyenv),
	cliManager(managerRbenv),
	cliManager(managerJenv),
	cliManager(managerRustup),
	cliManager(managerAsdf),
	{
		Key: managerSdkman, Label: managerSdkman,
		Bins: []string{binBash}, Args: []string{"-c", sdkmanVersionScript},
		Present: sdkmanInstalled,
	},
}

// packageManagerVersionRules maps a package manager to the way its version
// output is read. Managers without a matching rule fall back to the first
// version-like word of the line.
var packageManagerVersionRules = map[string]versionRule{
	// "apt 2.8.3 (amd64)" -> "2.8.3"
	managerApt: secondFieldAfterPrefix("apt "),
	// "Flatpak 1.14.6" -> "1.14.6"
	managerFlatpak: versionAfterPrefix("Flatpak "),
	// "snap    2.63" -> "2.63"
	managerSnap: secondFieldAfterPrefix(managerSnap),
	// "pip 24.0 from /usr/lib..." -> "24.0"
	managerPip: secondFieldAfterPrefix("pip "),
	// "cargo 1.70.0 (7c2f85da6 2023-05-31)" -> "1.70.0"
	managerCargo: secondFieldAfterPrefix("cargo "),
	// "go version go1.25.5 linux/amd64" -> "1.25.5"
	managerGo: goToolVersion,
	// "Homebrew 4.0.0" or just "4.0.0"
	managerBrew: orVerbatim(versionAfterPrefix("Homebrew ")),
	// "Pacman v6.0.1 - libalpm v13.0.1" -> "6.0.1"
	managerPacman: pacmanVersion,
	// These print just the version number ("7.0.14r161095" for VBoxManage).
	managerNpm:        verbatimVersion,
	managerPipx:       verbatimVersion,
	managerGem:        verbatimVersion,
	managerDnf:        verbatimVersion,
	managerYum:        verbatimVersion,
	managerChoco:      verbatimVersion,
	managerWinget:     verbatimVersion,
	managerVBoxManage: verbatimVersion,
}

// versionManagerVersionRules is the counterpart of packageManagerVersionRules
// for language version managers; sdkman relies on the fallback
// ("SDKMAN 5.18.2" or "script: 5.18.2" -> "5.18.2").
var versionManagerVersionRules = map[string]versionRule{
	// "0.40.3" - just the version number
	managerNvm: verbatimVersion,
	// "pyenv 2.3.0" -> "2.3.0"
	managerPyenv: orVerbatim(versionAfterPrefix("pyenv ")),
	// "rbenv 1.2.0" -> "1.2.0"
	managerRbenv: orVerbatim(versionAfterPrefix("rbenv ")),
	// "jenv 0.5.6" -> "0.5.6"
	managerJenv: orVerbatim(versionAfterPrefix("jenv ")),
	// "rustup 1.26.0 (5af9b9484 2023-04-05)" -> "1.26.0"
	managerRustup: orVerbatim(secondFieldAfterPrefix("rustup ")),
	// "v0.14.0" -> "0.14.0"
	managerAsdf: orVerbatim(versionAfterPrefix("v")),
}

// sdkmanInstalled reports whether SDKMAN's init script is in the home directory.
func sdkmanInstalled() bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(home, ".sdkman", "bin", "sdkman-init.sh"))
	return err == nil
}

// findManagerSpec returns the spec registered under key.
func findManagerSpec(key string, groups ...[]managerSpec) (managerSpec, bool) {
	for _, group := range groups {
		for _, spec := range group {
			if spec.Key == key {
				return spec, true
			}
		}
	}
	return managerSpec{}, false
}

// findPackageManagerSpec returns the package manager registered under key,
// whichever operating system it belongs to.
func findPackageManagerSpec(key string) (managerSpec, bool) {
	if spec, ok := findManagerSpec(key, runtimeManagerSpecs, infrastructureManagerSpecs); ok {
		return spec, true
	}
	for _, specs := range systemManagerSpecs {
		if spec, ok := findManagerSpec(key, specs); ok {
			return spec, true
		}
	}
	return managerSpec{}, false
}

// managerVersionOutput runs the manager's version command and returns its
// trimmed output, or "" when no executable is available or the command fails.
func managerVersionOutput(ctx context.Context, spec managerSpec) string {
	bin := spec.executable()
	if bin == "" {
		return ""
	}
	return toolVersionOutput(ctx, bin, spec.Args...)
}

// getPackageManagerVersion returns the version of a package manager
func getPackageManagerVersion(ctx context.Context, manager string) string {
	spec, ok := findPackageManagerSpec(manager)
	if !ok {
		return ""
	}
	return extractPackageManagerVersion(manager, managerVersionOutput(ctx, spec))
}

// extractPackageManagerVersion extracts clean version from package manager output
func extractPackageManagerVersion(manager, output string) string {
	return extractToolVersion(packageManagerVersionRules, versionLikeField(versionTrimChars), manager, output)
}

// getVersionManagerVersion returns the version of a language version manager
func getVersionManagerVersion(ctx context.Context, manager string) string {
	spec, ok := findManagerSpec(manager, versionManagerSpecs)
	if !ok {
		return ""
	}
	return extractVersionManagerVersion(manager, managerVersionOutput(ctx, spec))
}

// extractVersionManagerVersion extracts clean version from version manager output
func extractVersionManagerVersion(manager, output string) string {
	return extractToolVersion(versionManagerVersionRules, versionLikeField(versionTrimCharsV), manager, output)
}

// packageManagerGroup is one line of the "Package Managers" section.
type packageManagerGroup struct {
	Label    string
	Managers []toolVersion
}

// managerVersionFunc returns the version of the manager registered under key.
type managerVersionFunc func(ctx context.Context, key string) string

// managerCategory is one line of the "Package Managers" section before
// detection: the managers that belong on it and how their version is read.
type managerCategory struct {
	Label      string
	Specs      []managerSpec
	GetVersion managerVersionFunc
}

// managerProbe is an installed manager whose version is still to be read.
type managerProbe struct {
	Category   int
	Spec       managerSpec
	GetVersion managerVersionFunc
}

// detectManagers returns, per category, the installed managers in the order
// of their specs, each with the version reported by the category's
// GetVersion and decorated with any available update.
//
// Reading a version and looking up its update are independent from one
// manager to the next, so the installed managers of all categories are
// probed concurrently, statusProbeWorkers at a time.
func detectManagers(ctx context.Context, categories []managerCategory) []packageManagerGroup {
	groups := make([]packageManagerGroup, len(categories))
	var probes []managerProbe
	for i, category := range categories {
		groups[i].Label = category.Label
		for _, spec := range category.Specs {
			if spec.installed() {
				probes = append(probes, managerProbe{Category: i, Spec: spec, GetVersion: category.GetVersion})
			}
		}
	}

	versions := mapConcurrently(ctx, statusProbeWorkers, probes, func(ctx context.Context, probe managerProbe) string {
		return withUpdateHint(ctx, probe.Spec.Key, probe.GetVersion(ctx, probe.Spec.Key))
	})
	for i, probe := range probes {
		group := &groups[probe.Category]
		group.Managers = append(group.Managers, toolVersion{Label: probe.Spec.Label, Version: versions[i]})
	}
	return groups
}

// packageManagerCategories lists the lines of the "Package Managers"
// section for this operating system, in display order.
func packageManagerCategories() []managerCategory {
	return []managerCategory{
		{Label: "System", Specs: systemManagerSpecs[runtime.GOOS], GetVersion: getPackageManagerVersion},
		{Label: "Language", Specs: versionManagerSpecs, GetVersion: getVersionManagerVersion},
		{Label: "Runtime", Specs: runtimeManagerSpecs, GetVersion: getPackageManagerVersion},
		{Label: "Infrastructure", Specs: infrastructureManagerSpecs, GetVersion: getPackageManagerVersion},
	}
}

// gatherPackageManagers detects the available package managers by category.
func gatherPackageManagers(ctx context.Context) []packageManagerGroup {
	return detectManagers(ctx, packageManagerCategories())
}

// formatPackageManagers renders one aligned line per non-empty group.
func formatPackageManagers(groups []packageManagerGroup) string {
	var b strings.Builder
	for _, group := range groups {
		if len(group.Managers) == 0 {
			continue
		}
		fmt.Fprintf(&b, "  %-15s %s\n", group.Label+":", joinToolVersions(group.Managers))
	}
	return b.String()
}
