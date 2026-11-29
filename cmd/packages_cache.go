package cmd

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Counting what a package manager has installed means asking it for the
// whole list (`brew leaves`, `pip list`, `npm list -g`), which takes each of
// them from a tenth of a second to several. The count only changes when
// something is installed or removed, and every manager records that in a
// directory or file of its own. `allbctl status` therefore remembers the
// count for as long as the manager's executable and that state are
// unchanged, and asks again once either changes, after packageCountTTL, and
// with --refresh. The listings themselves (`status list-packages <manager>`,
// --detail) are never cached.

const (
	// packageCountTTL is how long a package count is served while the
	// package manager's state fingerprint is unchanged.
	packageCountTTL = 6 * time.Hour
	// unfingerprintedTTL is how long a count is served when nothing cheap
	// tells whether packages were installed or removed, and how long a
	// failed listing is remembered.
	unfingerprintedTTL = 10 * time.Minute

	answerKindPackageCount = "package-count"
)

// existingPaths returns the paths matching any of the glob patterns, in the
// order of patterns.
func existingPaths(patterns ...string) []string {
	var found []string
	for _, pattern := range patterns {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			continue
		}
		found = append(found, matches...)
	}
	return found
}

// packageStateHost is what locating a package manager's state needs from
// the machine. It is a seam: tests describe a machine of their own.
type packageStateHost struct {
	home   string
	getenv func(string) string
	// executable returns the path name resolves to on PATH, as found and
	// with symbolic links resolved; both "" when it is not installed.
	executable func(name string) (found, resolved string)
	// listening reports whether a server accepts connections at address.
	listening func(address string) bool
}

// localPackageStateHost reads this machine.
func localPackageStateHost() packageStateHost {
	return packageStateHost{
		home:      userHomeDir(),
		getenv:    os.Getenv,
		listening: listening,
		executable: func(name string) (string, string) {
			found, err := exec.LookPath(name)
			if err != nil {
				return "", ""
			}
			resolved, err := filepath.EvalSymlinks(found)
			if err != nil {
				resolved = found
			}
			return found, resolved
		},
	}
}

// prefixes returns the installation prefixes name may belong to: the
// directory above the "bin" it was found in and, when it is a symbolic
// link, the one above its target.
func (h packageStateHost) prefixes(name string) []string {
	found, resolved := h.executable(name)
	var prefixes []string
	for _, path := range []string{found, resolved} {
		if path == "" {
			continue
		}
		prefix := filepath.Dir(filepath.Dir(path))
		if len(prefixes) == 0 || prefixes[0] != prefix {
			prefixes = append(prefixes, prefix)
		}
	}
	return prefixes
}

// envOr returns the directory named by the environment variable key, or
// fallback when it is not set.
func (h packageStateHost) envOr(key, fallback string) string {
	if value := h.getenv(key); value != "" {
		return value
	}
	return fallback
}

// underEach joins every prefix with the path elements.
func underEach(prefixes []string, elements ...string) []string {
	paths := make([]string, 0, len(prefixes))
	for _, prefix := range prefixes {
		paths = append(paths, filepath.Join(append([]string{prefix}, elements...)...))
	}
	return paths
}

// packageStatePatterns returns glob patterns for the files and directories
// that change when the set of packages manager has installed changes. It
// is empty for a manager whose state allbctl does not know how to find.
//
// Only absolute patterns are returned: with the home directory unknown, or
// for a manager of another operating system, a pattern would otherwise be
// looked up relative to the working directory.
func packageStatePatterns(manager, bin string, host packageStateHost) []string {
	locate, known := packageStateLocators[manager]
	if !known {
		return nil
	}
	return slices.DeleteFunc(locate(bin, host), func(pattern string) bool { return !filepath.IsAbs(pattern) })
}

// fixedPackageState is the state of a manager that keeps it in the same
// place on every machine.
func fixedPackageState(paths ...string) func(string, packageStateHost) []string {
	return func(string, packageStateHost) []string { return paths }
}

// rpmDatabaseState locates the RPM database and the transaction histories
// of the tools built on it.
var rpmDatabaseState = fixedPackageState(
	"/var/lib/rpm/rpmdb.sqlite", "/var/lib/rpm/Packages", "/usr/lib/sysimage/rpm/rpmdb.sqlite",
	"/var/lib/dnf/history.sqlite", "/var/lib/yum/history",
)

// packageStateLocators says, per package manager, where its record of
// installed packages is.
var packageStateLocators = map[string]func(bin string, host packageStateHost) []string{
	mgrBrew:  brewPackageState,
	mgrNpm:   npmPackageState,
	mgrPip:   pipPackageState,
	mgrPipx:  pipxPackageState,
	mgrGem:   gemPackageState,
	mgrCargo: cargoPackageState,
	mgrVagrant: func(_ string, host packageStateHost) []string {
		return []string{filepath.Join(host.envOr("VAGRANT_HOME", filepath.Join(host.home, ".vagrant.d")), "boxes")}
	},
	mgrVBoxManage: func(_ string, host packageStateHost) []string {
		return []string{
			filepath.Join(host.envOr("VBOX_USER_HOME", filepath.Join(host.home, ".config", "VirtualBox")), "VirtualBox.xml"),
			filepath.Join(host.home, "Library", "VirtualBox", "VirtualBox.xml"),
			filepath.Join(host.home, ".VirtualBox", "VirtualBox.xml"),
		}
	},
	mgrDpkg: fixedPackageState("/var/lib/dpkg/status"),
	mgrApt:  fixedPackageState("/var/lib/apt/extended_states", "/var/lib/dpkg/status"),
	mgrRpm:  rpmDatabaseState,
	mgrDnf:  rpmDatabaseState,
	mgrYum:  rpmDatabaseState,
	mgrSnap: fixedPackageState("/var/lib/snapd/state.json"),
	mgrFlatpak: func(_ string, host packageStateHost) []string {
		return []string{"/var/lib/flatpak/app", filepath.Join(host.home, ".local", "share", "flatpak", "app")}
	},
	mgrPacman: fixedPackageState("/var/lib/pacman/local"),
	mgrChoco: func(_ string, host packageStateHost) []string {
		return []string{filepath.Join(host.envOr("ChocolateyInstall", `C:\ProgramData\chocolatey`), "lib")}
	},
	mgrScoop: func(_ string, host packageStateHost) []string {
		return []string{filepath.Join(host.envOr("SCOOP", filepath.Join(host.home, "scoop")), "apps")}
	},
}

// brewPackageState: installing or removing adds or removes a directory in
// Cellar or Caskroom; upgrading replaces a link in opt and linked.
func brewPackageState(bin string, host packageStateHost) []string {
	prefixes := host.prefixes(bin)
	if prefix := host.getenv("HOMEBREW_PREFIX"); prefix != "" {
		prefixes = append(prefixes, prefix)
	}
	return slices.Concat(
		underEach(prefixes, "Cellar"), underEach(prefixes, "Caskroom"),
		underEach(prefixes, "opt"), underEach(prefixes, "var", "homebrew", "linked"),
	)
}

// npmPackageState is the global node_modules directory, wherever the prefix
// puts it, and the scope directories in it: scoped packages live one
// directory further down.
func npmPackageState(bin string, host packageStateHost) []string {
	roots := underEach(host.prefixes(bin), "lib", "node_modules")
	if prefix := host.getenv("NPM_CONFIG_PREFIX"); prefix != "" {
		roots = append(roots, filepath.Join(prefix, "lib", "node_modules"), filepath.Join(prefix, "node_modules"))
	}
	if appData := host.getenv("APPDATA"); appData != "" {
		roots = append(roots, filepath.Join(appData, "npm", "node_modules"))
	}
	return append(slices.Concat(roots, underEach(roots, "@*")), filepath.Join(host.home, ".npmrc"))
}

// pipPackageState is every site-packages directory pip may install into:
// the interpreter's and the user's.
func pipPackageState(bin string, host packageStateHost) []string {
	prefixes := host.prefixes(bin)
	patterns := slices.Concat(
		underEach(prefixes, "lib", "python3*", "site-packages"),
		underEach(prefixes, "lib", "python3*", "dist-packages"),
		underEach(prefixes, "lib", "python3", "dist-packages"),
		underEach(prefixes, "local", "lib", "python3*", "dist-packages"),
		underEach(prefixes, "Lib", "site-packages"),
		[]string{
			filepath.Join(host.home, ".local", "lib", "python3*", "site-packages"),
			filepath.Join(host.home, "Library", "Python", "3*", "lib", "python", "site-packages"),
		},
	)
	if appData := host.getenv("APPDATA"); appData != "" {
		patterns = append(patterns, filepath.Join(appData, "Python", "Python3*", "site-packages"))
	}
	return patterns
}

func pipxPackageState(_ string, host packageStateHost) []string {
	return []string{
		filepath.Join(host.envOr("PIPX_HOME", filepath.Join(host.home, ".local", "pipx")), "venvs"),
		filepath.Join(host.home, ".local", "share", "pipx", "venvs"),
		filepath.Join(host.home, "Library", "Application Support", "pipx", "venvs"),
		filepath.Join(host.home, "pipx", "venvs"),
	}
}

// gemPackageState is the specifications directory of every gem path.
func gemPackageState(bin string, host packageStateHost) []string {
	patterns := underEach(host.prefixes(bin), "lib", "ruby", "gems", "*", "specifications")
	if gemHome := host.getenv("GEM_HOME"); gemHome != "" {
		patterns = append(patterns, filepath.Join(gemHome, "specifications"))
	}
	return append(patterns,
		filepath.Join(host.home, ".gem", "ruby", "*", "specifications"),
		filepath.Join(host.home, ".local", "share", "gem", "ruby", "*", "specifications"),
		"/Library/Ruby/Gems/*/specifications",
		"/var/lib/gems/*/specifications",
	)
}

func cargoPackageState(_ string, host packageStateHost) []string {
	cargoHome := host.envOr("CARGO_HOME", filepath.Join(host.home, ".cargo"))
	return []string{filepath.Join(cargoHome, ".crates.toml"), filepath.Join(cargoHome, ".crates2.json")}
}

// uncachedPackageCounts names the managers whose count is asked for every
// time: go's is a directory listing already.
var uncachedPackageCounts = map[string]bool{mgrGo: true}

// packageCountState fingerprints the record manager keeps of what it has
// installed. fingerprinted is false when no such record was found; asked is
// true when the count must then be asked for every time rather than be
// kept for unfingerprintedTTL.
func packageCountState(ctx context.Context, manager, bin string, host packageStateHost) (state string, fingerprinted, asked bool) {
	if manager == mgrOllama {
		// The list is the server's: without its manifests to go by,
		// nothing says that the answer is still the same a moment later.
		state, fingerprinted = ollamaModelState(ctx, host)
		return state, fingerprinted, !fingerprinted
	}
	paths := existingPaths(packageStatePatterns(manager, bin, host)...)
	return fileState(paths...), len(paths) > 0, false
}

// listedPackageCount asks manager for its listing and counts it. A failed
// listing is an error.
func listedPackageCount(ctx context.Context, manager string) (int, error) {
	listing := getPackages(ctx, manager)
	if strings.HasPrefix(listing, errorRunningPrefix) {
		failure, _, _ := strings.Cut(listing, "\n")
		return 0, errors.New(failure)
	}
	if listing == "" {
		return 0, nil
	}
	return countPackages(manager, listing), nil
}

// cachedPackageCount is the number of packages manager has installed, or 0
// when its listing fails. See the comment at the top of this file for when
// it is served from the cache.
func cachedPackageCount(ctx context.Context, manager string) int {
	return packageCountOn(ctx, manager, localPackageStateHost())
}

// packageCountOn is cachedPackageCount on the given machine.
func packageCountOn(ctx context.Context, manager string, host packageStateHost) int {
	ask := func(ctx context.Context) (int, error) { return listedPackageCount(ctx, manager) }

	pm, known := findPackageManager(manager)
	if !known {
		return 0
	}
	uncached := func() int {
		count, err := ask(ctx)
		if err != nil {
			return 0
		}
		return count
	}
	if uncachedPackageCounts[manager] {
		return uncached()
	}

	bin := pm.binary()
	state, fingerprinted, asked := packageCountState(ctx, manager, bin, host)
	if asked {
		return uncached()
	}
	question := toolQuestion{
		Kind:       answerKindPackageCount,
		Name:       manager,
		Bin:        bin,
		State:      state,
		TTL:        packageCountTTL,
		FailureTTL: unfingerprintedTTL,
	}
	if !fingerprinted {
		// Nothing says whether packages were installed since.
		question.TTL = unfingerprintedTTL
	}

	count, err := cachedToolAnswer(ctx, question, ask)
	if err != nil {
		return 0
	}
	return count
}
