package osagnostic

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// commandOn returns the "tool" command wired to a fake host.
func commandOn(fake *fakeHost) *InstallableCommand {
	ic := NewInstallableCommand("tool")
	ic.host = fake.host()
	return ic
}

func TestInstallableCommand_Name(t *testing.T) {
	ic := NewInstallableCommand("git")
	expected := "Installable Command: git"

	if ic.Name() != expected {
		t.Errorf("Expected %s, got %s", expected, ic.Name())
	}
}

func TestInstallableCommand_SetPackages(t *testing.T) {
	ic := NewInstallableCommand("git")

	ic.SetLinuxPackage("apt", "git-core").
		SetMacOSPackage("git").
		SetWindowsPackage("winget", "Git.Git")

	if ic.LinuxPackages["apt"] != "git-core" {
		t.Error("Failed to set Linux package")
	}
	if ic.MacOSPackage != "git" {
		t.Error("Failed to set macOS package")
	}
	if ic.WindowsPackages["winget"] != "Git.Git" {
		t.Error("Failed to set Windows package")
	}
}

func TestInstallableCommand_Validate(t *testing.T) {
	t.Run("on PATH", func(t *testing.T) {
		out, err := commandOn(&fakeHost{installed: []string{"tool"}}).Validate(context.Background())
		if err != nil {
			t.Errorf("Validate() error = %v, want nil", err)
		}
		if got, want := out.String(), "INSTALLED tool"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("not on PATH", func(t *testing.T) {
		out, err := commandOn(&fakeHost{}).Validate(context.Background())
		if err == nil {
			t.Error("Validate() should fail for a command that is not on PATH")
		}
		if got, want := out.String(), "NOT FOUND tool"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("a struct literal falls back to the real PATH", func(t *testing.T) {
		ic := InstallableCommand{CommandName: "allbctl-definitely-not-a-real-command"}
		if _, err := ic.Validate(context.Background()); err == nil {
			t.Error("Validate() should fail for a command that does not exist")
		}
	})
}

func TestInstallableCommand_Install_SkipsWhenAlreadyInstalled(t *testing.T) {
	fake := &fakeHost{goos: goosLinux, installed: []string{"tool", "apt"}}
	ic := commandOn(fake).SetLinuxPackage("apt", "tool-pkg")

	out, err := ic.Install(context.Background())
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(fake.commands) != 0 {
		t.Errorf("ran %v; nothing should run when the command is already installed", fake.commands)
	}
	if !strings.Contains(out.String(), "Already installed tool") {
		t.Errorf("output = %q, want 'Already installed'", out)
	}
}

func TestInstallableCommand_Install_ChoosesThePackageManager(t *testing.T) {
	testCases := []struct {
		name      string
		goos      string
		installed []string
		configure func(*InstallableCommand)
		want      string
	}{
		{
			name:      "linux uses the first available manager with its own package name",
			goos:      goosLinux,
			installed: []string{"dnf", "pacman"},
			configure: func(ic *InstallableCommand) {
				ic.SetLinuxPackage("apt", "tool-deb").
					SetLinuxPackage("dnf", "tool-rpm").
					SetLinuxPackage("pacman", "tool-arch")
			},
			want: "dnf install -y tool-rpm",
		},
		{
			name:      "linux pacman uses its own install syntax",
			goos:      goosLinux,
			installed: []string{"pacman"},
			configure: func(ic *InstallableCommand) { ic.SetLinuxPackage("pacman", "tool-arch") },
			want:      "pacman -S --noconfirm tool-arch",
		},
		{
			name:      "linux falls back to the generic package name",
			goos:      goosLinux,
			installed: []string{"apk"},
			configure: func(ic *InstallableCommand) {
				ic.SetLinuxPackage("apt", "tool-deb").SetLinuxPackage("generic", "tool-generic")
			},
			want: "apk add tool-generic",
		},
		{
			name:      "macOS uses Homebrew",
			goos:      goosDarwin,
			installed: []string{"brew"},
			configure: func(ic *InstallableCommand) { ic.SetMacOSPackage("tool-brew") },
			want:      "brew install tool-brew",
		},
		{
			// Regression: winget fails with 0x8a150042 on a fresh Windows
			// install unless source agreements are accepted up front.
			name:      "windows winget accepts source agreements",
			goos:      goosWindows,
			installed: []string{"winget", "choco"},
			configure: func(ic *InstallableCommand) {
				ic.SetWindowsPackage("winget", "Vendor.Tool").SetWindowsPackage("choco", "tool")
			},
			want: "cmd /c winget install --accept-source-agreements Vendor.Tool",
		},
		{
			name:      "windows skips managers without a configured package",
			goos:      goosWindows,
			installed: []string{"winget", "scoop"},
			configure: func(ic *InstallableCommand) { ic.SetWindowsPackage("scoop", "tool") },
			want:      "cmd /c scoop install tool",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeHost{goos: tc.goos, installed: tc.installed}
			ic := commandOn(fake)
			tc.configure(ic)

			out, err := ic.Install(context.Background())
			if err != nil {
				t.Fatalf("Install() error = %v\n%s", err, out)
			}
			if !slices.Equal(fake.commands, []string{tc.want}) {
				t.Errorf("commands = %q, want exactly %q", fake.commands, tc.want)
			}
			if fake.deadlines[0] <= 0 {
				t.Error("the installer ran without a deadline")
			}
			if !strings.Contains(out.String(), "Successfully installed tool") {
				t.Errorf("output = %q, want a success line", out)
			}
		})
	}
}

func TestInstallableCommand_Install_ReportsWhenNothingCanInstall(t *testing.T) {
	testCases := []struct {
		name      string
		goos      string
		installed []string
		configure func(*InstallableCommand)
		wantOut   string
	}{
		{
			name:      "linux without a package manager",
			goos:      goosLinux,
			configure: func(ic *InstallableCommand) { ic.SetLinuxPackage("generic", "tool") },
			wantOut:   "No supported package manager found for Linux",
		},
		{
			name:      "linux manager present but no package configured",
			goos:      goosLinux,
			installed: []string{"apt"},
			configure: func(*InstallableCommand) {},
			wantOut:   "No supported package manager found for Linux",
		},
		{
			name:      "macOS without a configured package",
			goos:      goosDarwin,
			installed: []string{"brew"},
			configure: func(*InstallableCommand) {},
			wantOut:   "No macOS package configured",
		},
		{
			name:      "macOS without Homebrew",
			goos:      goosDarwin,
			configure: func(ic *InstallableCommand) { ic.SetMacOSPackage("tool") },
			wantOut:   "Homebrew not found",
		},
		{
			name:      "windows without a package manager",
			goos:      goosWindows,
			configure: func(ic *InstallableCommand) { ic.SetWindowsPackage("winget", "Vendor.Tool") },
			wantOut:   "No supported package manager found for Windows",
		},
		{
			name:      "unsupported operating system",
			goos:      "plan9",
			configure: func(*InstallableCommand) {},
			wantOut:   "Unsupported OS: plan9",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeHost{goos: tc.goos, installed: tc.installed}
			ic := commandOn(fake)
			tc.configure(ic)

			out, err := ic.Install(context.Background())
			if err == nil {
				t.Fatal("Install() should fail when nothing can install the command")
			}
			if len(fake.commands) != 0 {
				t.Errorf("ran %v; nothing should run", fake.commands)
			}
			if !strings.Contains(out.String(), tc.wantOut) {
				t.Errorf("output = %q, want it to contain %q", out, tc.wantOut)
			}
		})
	}
}

func TestInstallableCommand_Install_ReportsInstallerFailure(t *testing.T) {
	want := errors.New("exit status 100")
	fake := &fakeHost{
		goos:      goosLinux,
		installed: []string{"apt"},
		results:   map[string]fakeResult{"apt": {output: "E: permission denied\n", err: want}},
	}
	ic := commandOn(fake).SetLinuxPackage("apt", "tool-deb")

	out, err := ic.Install(context.Background())
	if !errors.Is(err, want) {
		t.Fatalf("Install() error = %v, want the installer's error", err)
	}
	for _, fragment := range []string{"Using: apt install -y tool-deb", "E: permission denied", "Failed to install tool"} {
		if !strings.Contains(out.String(), fragment) {
			t.Errorf("output = %q, want it to contain %q", out, fragment)
		}
	}
}

func TestInstallableCommand_Uninstall(t *testing.T) {
	fake := &fakeHost{goos: goosLinux, installed: []string{"tool", "apt"}}

	out, err := commandOn(fake).Uninstall(context.Background())
	if err != nil {
		t.Errorf("Uninstall() error = %v, want nil", err)
	}
	if !strings.Contains(out.String(), "Cannot auto-uninstall tool") {
		t.Errorf("output = %q, want a manual-uninstall notice", out)
	}
	if len(fake.commands) != 0 {
		t.Errorf("ran %v; Uninstall must not run anything", fake.commands)
	}
}
