package cmd

import (
	"os"
	"path/filepath"
	"strings"
)

// contains reports whether the tool's state directory already holds at
// least one of the named entries.
func (h toolHome) contains(names ...string) bool {
	return anyEntryExists(h.candidates(hostGOOS, os.Getenv), names)
}

// anyEntryExists reports whether one of the directories holds one of the
// named entries.
func anyEntryExists(dirs, names []string) bool {
	for _, dir := range dirs {
		for _, name := range names {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return true
			}
		}
	}
	return false
}

// Several tools create their per-user state directory, and some start a
// background daemon, the first time they run — even for a read-only query.
// `allbctl status` must leave the host as it found it, so such tools are
// only invoked when their state directory already exists.

// toolHome says where a tool keeps its per-user state.
type toolHome struct {
	// envVar, when set in the environment, names the directory outright.
	envVar string
	// homeDir is the default location relative to the user's home
	// directory, written with forward slashes (e.g. ".config/gcloud").
	homeDir string
	// appDataDir is the default location relative to %APPDATA% on
	// Windows; empty when the tool does not use %APPDATA%.
	appDataDir string
}

var (
	// gnupgHome: native Windows GnuPG uses %APPDATA%\gnupg, while the
	// Git Bash / MSYS build uses ~/.gnupg like everywhere else.
	gnupgHome  = toolHome{envVar: "GNUPGHOME", homeDir: ".gnupg", appDataDir: "gnupg"}
	gcloudHome = toolHome{envVar: "CLOUDSDK_CONFIG", homeDir: ".config/gcloud", appDataDir: "gcloud"}
	azureHome  = toolHome{envVar: "AZURE_CONFIG_DIR", homeDir: ".azure"}
	// kubeHome is where kubectl writes its discovery and HTTP caches.
	kubeHome = toolHome{envVar: "KUBECACHEDIR", homeDir: ".kube"}
)

// candidates lists the directories the tool would use, most specific
// first. An explicit override is the only candidate when set. getenv is
// injected so the decision can be tested without the real environment.
func (h toolHome) candidates(goos string, getenv func(string) string) []string {
	if explicit := getenv(h.envVar); explicit != "" {
		return []string{explicit}
	}

	separator := "/"
	userHome := getenv("HOME")
	var candidates []string

	if goos == goosWindows {
		separator = `\`
		if appData := getenv("APPDATA"); appData != "" && h.appDataDir != "" {
			candidates = append(candidates, appData+separator+h.appDataDir)
		}
		if userHome == "" {
			userHome = getenv("USERPROFILE")
		}
	}

	if userHome != "" {
		candidates = append(candidates, userHome+separator+strings.ReplaceAll(h.homeDir, "/", separator))
	}
	return candidates
}

// exists reports whether the tool already has a state directory on this
// host, i.e. whether running it would not create one.
func (h toolHome) exists() bool {
	return anyDirExists(h.candidates(hostGOOS, os.Getenv))
}

// anyDirExists reports whether at least one of the paths is an existing
// directory.
func anyDirExists(paths []string) bool {
	for _, path := range paths {
		if stat, err := os.Stat(path); err == nil && stat.IsDir() {
			return true
		}
	}
	return false
}
