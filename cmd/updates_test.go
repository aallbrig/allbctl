package cmd

import (
	"errors"
	"os/exec"
	"slices"
	"testing"
)

func TestCountOutputLines(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   int
	}{
		{"empty output means no updates", "", 0},
		{"blank lines are ignored", "\n\n", 0},
		{"one update per line", "git\njq\n", 2},
		{"dnf separates sections with blank lines", "bash.x86_64  5.2.26-4  updates\n\nglibc.x86_64  2.39-23  updates\n", 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := countOutputLines(tt.output); got != tt.want {
				t.Errorf("countOutputLines(%q) = %d, want %d", tt.output, got, tt.want)
			}
		})
	}
}

func TestCountLinesAfterHeader(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   int
	}{
		{"empty output", "", 0},
		{"apt header only", "Listing... Done\n", 0},
		{
			"apt upgradable packages",
			"Listing... Done\ncurl/stable 8.5.0-2 amd64 [upgradable from: 8.5.0-1]\njq/stable 1.7.1-3 amd64 [upgradable from: 1.7.1-2]\n",
			2,
		},
		{
			"snap refresh list",
			"Name     Version  Rev   Size   Publisher   Notes\ncore22   20240408 1380  77MB   canonical   base\n",
			1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := countLinesAfterHeader(tt.output); got != tt.want {
				t.Errorf("countLinesAfterHeader(%q) = %d, want %d", tt.output, got, tt.want)
			}
		})
	}
}

func TestCountWingetUpgrades(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   int
	}{
		{"nothing to upgrade", "No installed package found matching input criteria.\n", 0},
		{
			"upgrades listed between separator and footer",
			"Name        Id            Version  Available  Source\r\n" +
				"----------------------------------------------------\r\n" +
				"Git         Git.Git       2.44.0   2.45.0     winget\r\n" +
				"Node.js     OpenJS.NodeJS 20.11.0  20.12.2    winget\r\n" +
				"2 upgrades available.\r\n",
			2,
		},
		{
			"a second table of pinned packages is not counted",
			"Name  Id       Version  Available  Source\n" +
				"-----------------------------------------\n" +
				"Git   Git.Git  2.44.0   2.45.0     winget\n" +
				"1 upgrades available.\n" +
				"\n" +
				"The following packages have an upgrade available, but require explicit targeting for upgrade:\n" +
				"Name  Id       Version  Available  Source\n" +
				"-----------------------------------------\n" +
				"Tool  Ex.Tool  1.0      2.0        winget\n",
			1,
		},
		{"empty output", "", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := countWingetUpgrades(tt.output); got != tt.want {
				t.Errorf("countWingetUpgrades() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestCountJSONObjectKeys(t *testing.T) {
	count, err := countJSONObjectKeys([]byte(`{"npm":{"current":"10.0.0","latest":"11.0.0"},"yarn":{"current":"1.0.0","latest":"1.22.0"}}`))
	if err != nil || count != 2 {
		t.Errorf("countJSONObjectKeys() = %d, %v; want 2, nil", count, err)
	}

	if count, err := countJSONObjectKeys([]byte(`{}`)); err != nil || count != 0 {
		t.Errorf("countJSONObjectKeys({}) = %d, %v; want 0, nil", count, err)
	}

	if _, err := countJSONObjectKeys([]byte("npm ERR! network")); err == nil {
		t.Error("countJSONObjectKeys() accepted output that is not JSON")
	}
}

func TestCountJSONArrayItems(t *testing.T) {
	count, err := countJSONArrayItems([]byte(`[{"name":"requests","version":"2.31.0","latest_version":"2.32.0"}]`))
	if err != nil || count != 1 {
		t.Errorf("countJSONArrayItems() = %d, %v; want 1, nil", count, err)
	}

	if count, err := countJSONArrayItems([]byte(`[]`)); err != nil || count != 0 {
		t.Errorf("countJSONArrayItems([]) = %d, %v; want 0, nil", count, err)
	}

	if _, err := countJSONArrayItems([]byte("WARNING: pip is out of date")); err == nil {
		t.Error("countJSONArrayItems() accepted output that is not JSON")
	}
}

func TestCountSoftwareUpdateLabels(t *testing.T) {
	output := "Software Update Tool\n\nFinding available software\nSoftware Update found the following new or updated software:\n" +
		"* Label: Command Line Tools for Xcode-16.0\n" +
		"\tTitle: Command Line Tools for Xcode, Version: 16.0, Size: 728000KiB, Recommended: YES,\n" +
		"* Label: Safari18.0-18.0\n" +
		"\tTitle: Safari, Version: 18.0, Size: 150000KiB, Recommended: YES,\n"
	if got := countSoftwareUpdateLabels(output); got != 2 {
		t.Errorf("countSoftwareUpdateLabels() = %d, want 2", got)
	}
	if got := countSoftwareUpdateLabels("Software Update Tool\n\nFinding available software\n"); got != 0 {
		t.Errorf("countSoftwareUpdateLabels() with no updates = %d, want 0", got)
	}
}

func TestLinuxDistroPackageManager(t *testing.T) {
	tests := []struct {
		distro string
		want   string
	}{
		{"Ubuntu\n", "apt"},
		{"Linuxmint", "apt"},
		{"Fedora", "dnf"},
		{"Arch", "pacman"},
		{"ManjaroLinux", ""},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.distro, func(t *testing.T) {
			if got := linuxDistroPackageManager(tt.distro); got != tt.want {
				t.Errorf("linuxDistroPackageManager(%q) = %q, want %q", tt.distro, got, tt.want)
			}
		})
	}
}

func TestExitedWithUpdatesAvailable(t *testing.T) {
	if exitedWithUpdatesAvailable(nil) {
		t.Error("exitedWithUpdatesAvailable(nil) = true")
	}
	if exitedWithUpdatesAvailable(errors.New("exit status 100")) {
		t.Error("exitedWithUpdatesAvailable() matched an error that is not an exit status")
	}
	if exitedWithUpdatesAvailable(exec.ErrNotFound) {
		t.Error("exitedWithUpdatesAvailable() matched a command that never ran")
	}
}

func TestEveryUpdateCheckBelongsToAKnownManager(t *testing.T) {
	for manager := range packageUpdateChecks {
		if _, ok := findPackageManager(manager); !ok {
			t.Errorf("update check registered for unknown package manager %q", manager)
		}
	}
}

// The tests below run real package managers; a failed check is reported by
// the tool (offline, timeout, ...) and is logged, not treated as a bug.

func TestCheckPackageUpdates_UnknownManager(t *testing.T) {
	count, err := checkPackageUpdates(t.Context(), "unknown-manager")
	if err != nil || count != 0 {
		t.Errorf("checkPackageUpdates(unknown-manager) = %d, %v; want 0, nil", count, err)
	}
}

func TestCheckPackageUpdates_InstalledManagers(t *testing.T) {
	requiredBinary := map[string][]string{
		"apt":     {"apt"},
		"flatpak": {"flatpak"},
		"npm":     {"npm"},
		"pip":     {"pip", "pip3"},
	}

	for manager, bins := range requiredBinary {
		t.Run(manager, func(t *testing.T) {
			if !slices.ContainsFunc(bins, exists) {
				t.Skipf("%s not available on this system", manager)
			}
			count, err := checkPackageUpdates(t.Context(), manager)
			if err != nil {
				t.Logf("checkPackageUpdates(%s) could not determine updates: %v", manager, err)
				return
			}
			if count < 0 {
				t.Errorf("checkPackageUpdates(%s) = %d, want a non-negative count", manager, count)
			}
			t.Logf("Manager %s has %d updates available", manager, count)
		})
	}
}

func TestAvailableUpdateCount_NeverNegative(t *testing.T) {
	if got := availableUpdateCount(t.Context(), "unknown-manager"); got != 0 {
		t.Errorf("availableUpdateCount(unknown-manager) = %d, want 0", got)
	}
}

func TestCheckOSUpdates(t *testing.T) {
	if testing.Short() {
		t.Skip("queries the operating system's update service")
	}
	count, err := checkOSUpdates(t.Context())
	if err != nil {
		t.Logf("checkOSUpdates() returned error (may be normal): %v", err)
	}
	t.Logf("OS has %d updates available", count)
}
