package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCountPackages(t *testing.T) {
	tests := []struct {
		name    string
		manager string
		output  string
		want    int
	}{
		{"apt counts every line", "apt", "package1\npackage2\npackage3\n", 3},
		{"error output counts as none", "apt", "Error running command: exit status 1", 0},
		{"empty output", "apt", "", 0},
		{"whitespace-only output", "brew", " \n\n", 0},
		{"dpkg counts install selections", "dpkg", "adduser\t\tinstall\napt\t\tinstall\nold-pkg\t\tdeinstall\nheld\t\thold\n", 2},
		{"rpm counts every line", "rpm", "bash-5.2.26-3.fc40.x86_64\nglibc-2.39-22.fc40.x86_64\n", 2},
		{
			"snap skips its header", "snap",
			"Name  Version  Rev  Tracking  Publisher  Notes\ncore22  20240111  1122  latest/stable  canonical  base\n", 1,
		},
		{"flatpak skips a Name header", "flatpak", "Name\tApplication ID\nFirefox\torg.mozilla.firefox\nGIMP\torg.gimp.GIMP\n", 2},
		{"flatpak without header", "flatpak", "Firefox\torg.mozilla.firefox\n", 1},
		{"brew skips blank lines", "brew", "git\njq\n\nfirefox\n", 3},
		{
			"winget skips header and separator", "winget",
			"Name      Id          Version\n-----------------------------\n" +
				"Git       Git.Git     2.45.0\n7-Zip     7zip.7zip   24.05\n", 2,
		},
		{"winget with only a header", "winget", "Name      Id          Version\n", 0},
		{"scoop skips header and separator", "scoop", "Name Version Source\n---- ------- ------\njq   1.7.1   main\n", 1},
		{
			"choco skips banner and footer", "choco",
			"Chocolatey v2.2.2\ngit 2.45.0\nnodejs 20.11.0\n2 packages installed.\n", 2,
		},
		{
			"npm counts top-level tree entries", "npm",
			"/usr/local/lib\n├── package1@1.0.0\n├── package2@2.0.0\n└── package3@3.0.0\n", 3,
		},
		{"pip subtracts two header lines", "pip", "Package    Version\n---------- -------\npkg1       1.0.0\npkg2       2.0.0\n", 2},
		{"pip with only headers", "pip", "Package    Version\n---------- -------\n", 0},
		{
			"pipx counts package rows", "pipx",
			"venvs are in /tmp/venvs\napps are exposed on your $PATH at /tmp/bin\n   package    pkg1\n    - pkg1\n   package    pkg2\n", 2,
		},
		{"gem counts non-empty lines", "gem", "bundler (2.5.6)\n\nrake (13.1.0)\n", 2},
		{"cargo counts crates, not the binaries they installed", "cargo", sampleCargoInstallList, 3},
		{"cargo with CRLF line endings", "cargo", "ripgrep v14.1.0:\r\n    rg.exe\r\nfd-find v10.2.0:\r\n    fd.exe\r\n", 2},
		{"cargo with nothing installed", "cargo", "", 0},
		{"go counts binaries", "go", "gopls\nstaticcheck\n", 2},
		{
			"ollama skips its header", "ollama",
			"NAME                 ID              SIZE      MODIFIED\n" +
				"llama3.2:latest      a80c4f17acd5    2.0 GB    3 days ago\n" +
				"codellama:latest     8fdf8f752f6e    3.8 GB    2 weeks ago\n" +
				"qwen2.5-coder:latest 6c701bcd39d9    4.7 GB    1 week ago\n", 3,
		},
		{"ollama with only a header", "ollama", "NAME    ID    SIZE    MODIFIED\n", 0},
		{
			"vagrant counts boxes", "vagrant",
			"example/windows-10 (virtualbox, 2511.0.0, (amd64))\nubuntu/focal64            (virtualbox, 20240821.0.0)\n", 2,
		},
		{"vagrant empty", "vagrant", "", 0},
		{
			"vboxmanage counts VMs", "vboxmanage",
			"\"VM1\" {12345678-1234-1234-1234-123456789012}\n\"VM2\" {87654321-4321-4321-4321-210987654321}", 2,
		},
		{"vboxmanage empty", "vboxmanage", "", 0},
		{"unknown manager counts every line", "unknown", "a\nb\n", 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := countPackages(tt.manager, tt.output); got != tt.want {
				t.Errorf("countPackages(%q, %q) = %d, want %d", tt.manager, tt.output, got, tt.want)
			}
		})
	}
}

// sampleCargoInstallList is `cargo install --list` with a registry crate,
// one that installed several binaries, and one built from a git repository.
const sampleCargoInstallList = `cargo-edit v0.12.2:
    cargo-add
    cargo-rm
    cargo-set-version
    cargo-upgrade
example-tool v0.3.1 (https://example.test/dev/example-tool#0123abcd):
    example-tool
ripgrep v14.1.0:
    rg
`

func TestDetectPackageManagers(t *testing.T) {
	everything := func(packageManager) bool { return true }
	crossPlatform := []string{"npm", "pip", "pipx", "gem", "cargo", "go", "ollama", "vagrant", "vboxmanage"}

	tests := []struct {
		name      string
		goos      string
		installed func(packageManager) bool
		want      []string
	}{
		{
			"linux lists system managers first", "linux", everything,
			append([]string{"dpkg", "rpm", "apt", "snap", "flatpak", "dnf", "yum", "pacman"}, crossPlatform...),
		},
		{"darwin only has brew", "darwin", everything, append([]string{"brew"}, crossPlatform...)},
		{"windows", "windows", everything, append([]string{"choco", "winget", "scoop"}, crossPlatform...)},
		{"other systems get the cross-platform managers", "freebsd", everything, crossPlatform},
		{"nothing installed", "linux", func(packageManager) bool { return false }, nil},
		{
			"only installed managers are reported", "linux",
			func(pm packageManager) bool { return pm.name == "apt" || pm.name == "npm" || pm.name == "brew" },
			[]string{"apt", "npm"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectPackageManagers(tt.goos, tt.installed)
			if !slices.Equal(got, tt.want) {
				t.Errorf("detectPackageManagers(%q) = %v, want %v", tt.goos, got, tt.want)
			}
		})
	}
}

func TestPackageManagerRegistryIsWellFormed(t *testing.T) {
	seen := make(map[string]bool)
	for _, pm := range packageManagers {
		if seen[pm.name] {
			t.Errorf("package manager %q is registered twice", pm.name)
		}
		seen[pm.name] = true

		if len(pm.candidates()) == 0 || pm.binary() == "" {
			t.Errorf("package manager %q has no binary to run", pm.name)
		}
		if pm.list == nil && len(pm.args) == 0 {
			t.Errorf("package manager %q has neither list arguments nor a list function", pm.name)
		}
		if pm.list != nil && pm.display == "" {
			t.Errorf("package manager %q has a list function but no display command", pm.name)
		}
	}
}

func TestGetQueryCommand(t *testing.T) {
	tests := []struct {
		manager string
		want    string
	}{
		{"dpkg", "dpkg --get-selections"},
		{"apt", "apt-mark showmanual"},
		{"snap", "snap list --color=never"},
		{"flatpak", "flatpak list --app --columns=name,application"},
		{"brew", "brew leaves && brew list --cask"},
		{"dnf", "dnf repoquery --userinstalled --qf '%{name}'"},
		{"winget", "winget list"},
		{"npm", "npm list -g --depth=0"},
		{"go", "ls -1 $(go env GOPATH)/bin"},
		{"vagrant", "vagrant box list"},
		{"vboxmanage", "VBoxManage list vms"},
		{"unknown", ""},
	}

	for _, tt := range tests {
		t.Run(tt.manager, func(t *testing.T) {
			if got := getQueryCommand(tt.manager); got != tt.want {
				t.Errorf("getQueryCommand(%q) = %q, want %q", tt.manager, got, tt.want)
			}
		})
	}
}

func TestGetQueryCommand_PipUsesAnInstalledBinary(t *testing.T) {
	got := getQueryCommand("pip")
	if got != "pip3 list --format=columns" && got != "pip list --format=columns" {
		t.Errorf("getQueryCommand(pip) = %q, want pip or pip3 with --format=columns", got)
	}
}

func TestGetCommandForManager(t *testing.T) {
	tests := []struct {
		manager string
		want    string
	}{
		{"apt", "apt-mark"},
		{"vboxmanage", "VBoxManage"},
		{"brew", "brew"},
		// Unknown names are looked up on PATH as given.
		{"not-a-manager", "not-a-manager"},
	}

	for _, tt := range tests {
		t.Run(tt.manager, func(t *testing.T) {
			if got := getCommandForManager(tt.manager); got != tt.want {
				t.Errorf("getCommandForManager(%q) = %q, want %q", tt.manager, got, tt.want)
			}
		})
	}
}

func TestFormatPackageCount(t *testing.T) {
	tests := []struct {
		name        string
		manager     string
		count       int
		updateCount int
		want        string
	}{
		{"packages", "brew", 42, 0, "brew:           42 packages"},
		{"packages wanting updates", "apt", 120, 3, "apt:            120 packages (3 want updates)"},
		{"ollama counts models", "ollama", 2, 0, "ollama:         2 models"},
		{"ollama models wanting updates", "ollama", 2, 1, "ollama:         2 models (1 wants an update)"},
		{"vagrant counts VMs", "vagrant", 1, 0, "vagrant:        1 VM"},
		{"vboxmanage counts VMs", "vboxmanage", 4, 0, "vboxmanage:     4 VMs"},
		{"unknown managers count packages", "mystery", 1, 0, "mystery:        1 package"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatPackageCount(tt.manager, tt.count, tt.updateCount); got != tt.want {
				t.Errorf("formatPackageCount() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatCommandError(t *testing.T) {
	got := formatCommandError("brew leaves", errors.New("exit status 1"))
	want := "Error running brew leaves: exit status 1"
	if got != want {
		t.Errorf("formatCommandError() = %q, want %q", got, want)
	}
	if countPackages("brew", got) != 0 {
		t.Error("a command error must not be counted as a package")
	}
}

func TestJoinFileNames(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"gopls", "staticcheck"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatalf("creating %s: %v", name, err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "a-directory"), 0o750); err != nil {
		t.Fatalf("creating directory: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading %s: %v", dir, err)
	}
	if got, want := joinFileNames(entries), "gopls\nstaticcheck"; got != want {
		t.Errorf("joinFileNames() = %q, want %q", got, want)
	}
}

func TestFormatDpkgLogInstalls(t *testing.T) {
	output := "2026-01-06 17:08:49 install sqlite3:amd64 <none> 3.45.1-1ubuntu2.5\n" +
		"2026-01-07 09:00:01 install jq <none> 1.7.1\n" +
		"truncated line\n"
	want := "  2026-01-06 17:08:49 - sqlite3\n  2026-01-07 09:00:01 - jq\n"
	if got := formatDpkgLogInstalls(output); got != want {
		t.Errorf("formatDpkgLogInstalls() = %q, want %q", got, want)
	}
}

func TestFormatNpmRootListing(t *testing.T) {
	output := "drwxrwxr-x 4 user user 4096 Dec 31 13:54 some-package\n" +
		"drwxrwxr-x 9 user user 4096 Nov  2  2025 older-package\n" +
		"total 8\n"
	want := "  Dec 31 13:54 - some-package\n  Nov 2 2025 - older-package\n"
	if got := formatNpmRootListing(output); got != want {
		t.Errorf("formatNpmRootListing() = %q, want %q", got, want)
	}
}

func TestIndentLines(t *testing.T) {
	got := indentLines("2026-01-06 17:08:49 - requests (2.32.0)\n2026-01-05 10:00:00 - pip (24.0)\n")
	want := "  2026-01-06 17:08:49 - requests (2.32.0)\n  2026-01-05 10:00:00 - pip (24.0)\n"
	if got != want {
		t.Errorf("indentLines() = %q, want %q", got, want)
	}
}

func TestGetRecentPackagesCommand(t *testing.T) {
	tests := []struct {
		manager  string
		contains string
	}{
		{"apt", "dpkg.log"},
		{"dpkg", "dpkg.log"},
		{"npm", "npm root"},
		{"pip", "pkg_resources"},
	}

	for _, tt := range tests {
		t.Run(tt.manager, func(t *testing.T) {
			if got := getRecentPackagesCommand(tt.manager); !strings.Contains(got, tt.contains) {
				t.Errorf("getRecentPackagesCommand(%q) = %q, want it to contain %q", tt.manager, got, tt.contains)
			}
		})
	}

	if got := getRecentPackagesCommand("unknown"); got != "" {
		t.Errorf("getRecentPackagesCommand(unknown) = %q, want empty", got)
	}
}

// The tests below run real commands; they only assert what holds on any host.

func TestExists(t *testing.T) {
	if !exists("go") {
		t.Error(`exists("go") = false; the Go toolchain is on PATH while tests run`)
	}
	if exists("allbctl-definitely-not-a-real-command") {
		t.Error("exists() = true for a command that does not exist")
	}
}

func TestRunCmd_InvalidCommand(t *testing.T) {
	output := runCmd(t.Context(), "allbctl-definitely-not-a-real-command")
	if !strings.HasPrefix(output, "Error running allbctl-definitely-not-a-real-command: ") {
		t.Errorf("runCmd() = %q, want an \"Error running\" message", output)
	}
}

func TestGetPackages_UnknownManager(t *testing.T) {
	if result := getPackages(t.Context(), "unknown"); result != "" {
		t.Errorf("Expected empty string for unknown manager, got '%s'", result)
	}
}

func TestGetPackages_DetectedManagers(t *testing.T) {
	requireHostProbes(t)
	managers := getDetectedPackageManagers()
	listings := collectPackages(t.Context(), managers)
	if len(listings) != len(managers) {
		t.Fatalf("collectPackages returned %d listings for %d managers", len(listings), len(managers))
	}
	for i, m := range managers {
		t.Logf("%s: %d packages", m, countPackages(m, listings[i]))
	}
}

func TestGetRecentPackages_UnknownManager(t *testing.T) {
	if result := getRecentPackages(t.Context(), "unknown"); result != "" {
		t.Errorf("Expected empty string for unknown manager, got '%s'", result)
	}
}

func TestGetRecentPackages_KnownManagersDoNotFail(t *testing.T) {
	requireHostProbes(t)
	for manager := range recentPackagesQueries {
		for line := range strings.SplitSeq(getRecentPackages(t.Context(), manager), "\n") {
			if line != "" && !strings.HasPrefix(line, "  ") {
				t.Errorf("getRecentPackages(%q) line %q is not indented", manager, line)
			}
		}
	}
}

// The text summary of "status list-packages" deliberately skips the slow
// update check, so its help must not promise the summary of "status".
func TestListPackagesHelp_DoesNotPromiseUpdateCounts(t *testing.T) {
	help := ListPackagesCmd.Long
	if strings.Contains(help, "the same summary") {
		t.Errorf("help claims the same summary as status:\n%s", help)
	}
	for _, want := range []string{"without the \"(N want updates)\" hints", "allbctl status list-packages apt"} {
		if !strings.Contains(help, want) {
			t.Errorf("help does not contain %q:\n%s", want, help)
		}
	}
}
