package osagnostic

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/aallbrig/allbctl/pkg/model"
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
		out, err := commandOn(&fakeHost{installed: []string{"tool"}}).Validate(t.Context())
		if err != nil {
			t.Errorf("Validate() error = %v, want nil", err)
		}
		if got, want := out.String(), "INSTALLED tool"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("not on PATH", func(t *testing.T) {
		out, err := commandOn(&fakeHost{}).Validate(t.Context())
		if err == nil {
			t.Error("Validate() should fail for a command that is not on PATH")
		}
		if got, want := out.String(), "NOT FOUND tool"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("a struct literal falls back to the real PATH", func(t *testing.T) {
		ic := InstallableCommand{CommandName: "allbctl-definitely-not-a-real-command"}
		if _, err := ic.Validate(t.Context()); err == nil {
			t.Error("Validate() should fail for a command that does not exist")
		}
	})
}

func TestInstallableCommand_Install_SkipsWhenAlreadyInstalled(t *testing.T) {
	fake := &fakeHost{goos: goosLinux, installed: []string{"tool", "apt"}}
	ic := commandOn(fake).SetLinuxPackage("apt", "tool-pkg")

	out, err := ic.Install(t.Context())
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

			out, err := ic.Install(t.Context())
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

// TestInstallableCommand_Install_WithoutAWayToInstallIsAManualStep is the
// regression test for `bootstrap install` exiting 1 on a machine without
// Homebrew (or any supported package manager): allbctl attempted nothing,
// so nothing failed; the user is told what to install.
func TestInstallableCommand_Install_WithoutAWayToInstallIsAManualStep(t *testing.T) {
	testCases := []struct {
		name      string
		goos      string
		installed []string
		configure func(*InstallableCommand)
		wantOut   string
		wantStep  string
	}{
		{
			name:      "linux without a package manager",
			goos:      goosLinux,
			configure: func(ic *InstallableCommand) { ic.SetLinuxPackage("generic", "tool") },
			wantOut:   "No supported package manager found for Linux",
			wantStep:  "install tool yourself: none of apt, dnf, yum, pacman, zypper, apk is on PATH",
		},
		{
			name:      "linux manager present but no package configured",
			goos:      goosLinux,
			installed: []string{"apt"},
			configure: func(*InstallableCommand) {},
			wantOut:   "No package configured for tool",
			wantStep:  "install tool yourself: allbctl does not know its Linux package",
		},
		{
			name:      "linux package configured only for a manager that is absent",
			goos:      goosLinux,
			installed: []string{"apt"},
			configure: func(ic *InstallableCommand) { ic.SetLinuxPackage("pacman", "tool") },
			wantOut:   "No package configured for tool",
			wantStep:  "install tool yourself: allbctl does not know its Linux package",
		},
		{
			name:      "macOS without a configured package",
			goos:      goosDarwin,
			installed: []string{"brew"},
			configure: func(*InstallableCommand) {},
			wantOut:   "No package configured for tool",
			wantStep:  "install tool yourself: allbctl does not know its Homebrew package",
		},
		{
			name:      "macOS without Homebrew",
			goos:      goosDarwin,
			configure: func(ic *InstallableCommand) { ic.SetMacOSPackage("tool") },
			wantOut:   "Homebrew not found",
			wantStep:  "install Homebrew (https://brew.sh/), then run: brew install tool",
		},
		{
			name:      "windows without a package manager",
			goos:      goosWindows,
			configure: func(ic *InstallableCommand) { ic.SetWindowsPackage("winget", "Vendor.Tool") },
			wantOut:   "No supported package manager found for Windows",
			wantStep:  "install tool yourself: none of winget, choco, scoop is on PATH",
		},
		{
			name:      "windows manager present but no package configured",
			goos:      goosWindows,
			installed: []string{"scoop"},
			configure: func(ic *InstallableCommand) { ic.SetWindowsPackage("winget", "Vendor.Tool") },
			wantOut:   "No package configured for tool",
			wantStep:  "install tool yourself: allbctl does not know its Windows package",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeHost{goos: tc.goos, installed: tc.installed}
			ic := commandOn(fake)
			tc.configure(ic)

			out, err := ic.Install(t.Context())

			instruction, ok := model.ManualInstruction(err)
			if !ok {
				t.Fatalf("Install() error = %v, want a manual step", err)
			}
			if instruction != tc.wantStep {
				t.Errorf("instruction = %q, want %q", instruction, tc.wantStep)
			}
			if len(fake.commands) != 0 {
				t.Errorf("ran %v; nothing should run", fake.commands)
			}
			text := out.String()
			if !strings.Contains(text, tc.wantOut) || !strings.Contains(text, tc.wantStep) {
				t.Errorf("output = %q, want it to contain %q and the instruction", text, tc.wantOut)
			}
			if strings.Contains(text, "❌") || strings.Contains(text, "Failed to install") {
				t.Errorf("output = %q, want no failure mark: nothing was attempted", text)
			}
		})
	}
}

// An operating system allbctl has no installer for is a real failure: no
// instruction would help.
func TestInstallableCommand_Install_UnsupportedOSFails(t *testing.T) {
	fake := &fakeHost{goos: "plan9"}

	out, err := commandOn(fake).Install(t.Context())

	if err == nil || model.IsManualStep(err) {
		t.Fatalf("Install() error = %v, want a failure that is not a manual step", err)
	}
	if len(fake.commands) != 0 {
		t.Errorf("ran %v; nothing should run", fake.commands)
	}
	if !strings.Contains(out.String(), "Unsupported OS: plan9") {
		t.Errorf("output = %q, want the unsupported OS named", out)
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

	out, err := ic.Install(t.Context())
	if !errors.Is(err, want) {
		t.Fatalf("Install() error = %v, want the installer's error", err)
	}
	for _, fragment := range []string{"Using: apt install -y tool-deb", "E: permission denied", "Failed to install tool"} {
		if !strings.Contains(out.String(), fragment) {
			t.Errorf("output = %q, want it to contain %q", out, fragment)
		}
	}
}

// Linux package managers need root. The cases below never run anything:
// the fake host records the command lines and answers from its results.

func TestInstallableCommand_Install_AsRootRunsThePackageManagerDirectly(t *testing.T) {
	fake := &fakeHost{goos: goosLinux, uid: 0, installed: []string{"apt", "sudo"}}
	ic := commandOn(fake).SetLinuxPackage("apt", "tool-deb")

	if out, err := ic.Install(t.Context()); err != nil {
		t.Fatalf("Install() error = %v\n%s", err, out)
	}
	if want := []string{"apt install -y tool-deb"}; !slices.Equal(fake.commands, want) {
		t.Errorf("commands = %q, want %q", fake.commands, want)
	}
}

func TestInstallableCommand_Install_UsesSudoWhenItWillNotPrompt(t *testing.T) {
	fake := &fakeHost{goos: goosLinux, uid: 1000, installed: []string{"apt", "sudo"}}
	ic := commandOn(fake).SetLinuxPackage("apt", "tool-deb")

	out, err := ic.Install(t.Context())
	if err != nil {
		t.Fatalf("Install() error = %v\n%s", err, out)
	}
	// -n makes sudo fail instead of asking for a password.
	want := []string{"sudo -n true", "sudo -n apt install -y tool-deb"}
	if !slices.Equal(fake.commands, want) {
		t.Errorf("commands = %q, want %q", fake.commands, want)
	}
	if !strings.Contains(out.String(), "Using: sudo -n apt install -y tool-deb") {
		t.Errorf("output = %q, want the command that was run", out)
	}
}

// TestInstallableCommand_Install_WithoutPrivilegeIsAManualStep is the
// regression test for `apt install -y gh` being run, and failing, as an
// ordinary user.
func TestInstallableCommand_Install_WithoutPrivilegeIsAManualStep(t *testing.T) {
	testCases := []struct {
		name         string
		installed    []string
		wantCommands []string
		wantStep     string
	}{
		{
			name:         "sudo would ask for a password",
			installed:    []string{"apt", "sudo"},
			wantCommands: []string{"sudo -n true"},
			wantStep:     "run: sudo apt install -y tool-deb",
		},
		{
			name:         "sudo is not installed",
			installed:    []string{"apt"},
			wantCommands: nil,
			wantStep:     "run as root: apt install -y tool-deb",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeHost{
				goos: goosLinux, uid: 1000, installed: tc.installed,
				results: map[string]fakeResult{
					"sudo -n true": {output: "sudo: a password is required\n", err: errors.New("exit status 1")},
				},
			}
			ic := commandOn(fake).SetLinuxPackage("apt", "tool-deb")

			out, err := ic.Install(t.Context())

			instruction, ok := model.ManualInstruction(err)
			if !ok {
				t.Fatalf("Install() error = %v, want a manual step", err)
			}
			if instruction != tc.wantStep {
				t.Errorf("instruction = %q, want %q", instruction, tc.wantStep)
			}
			if !slices.Equal(fake.commands, tc.wantCommands) {
				t.Errorf("commands = %q, want %q: the package manager must not be attempted", fake.commands, tc.wantCommands)
			}
			if !strings.Contains(out.String(), tc.wantStep) || strings.Contains(out.String(), "Failed to install") {
				t.Errorf("output = %q, want the instruction and no failure line", out)
			}
		})
	}
}

func TestInstallableCommand_Install_SudoInstallFailureIsARealFailure(t *testing.T) {
	want := errors.New("exit status 100")
	fake := &fakeHost{
		goos: goosLinux, uid: 1000, installed: []string{"apt", "sudo"},
		results: map[string]fakeResult{
			"sudo -n apt install -y tool-deb": {output: "E: Unable to locate package tool-deb\n", err: want},
		},
	}
	ic := commandOn(fake).SetLinuxPackage("apt", "tool-deb")

	_, err := ic.Install(t.Context())
	if !errors.Is(err, want) || model.IsManualStep(err) {
		t.Errorf("Install() error = %v, want the installer's own failure", err)
	}
}

func TestInstallableCommand_Install_OnlyLinuxElevates(t *testing.T) {
	fake := &fakeHost{goos: goosDarwin, uid: 501, installed: []string{"brew", "sudo"}}
	ic := commandOn(fake).SetMacOSPackage("tool-brew")

	if out, err := ic.Install(t.Context()); err != nil {
		t.Fatalf("Install() error = %v\n%s", err, out)
	}
	// Homebrew refuses to run as root.
	if want := []string{"brew install tool-brew"}; !slices.Equal(fake.commands, want) {
		t.Errorf("commands = %q, want %q", fake.commands, want)
	}
}

func TestInstallableCommand_Uninstall(t *testing.T) {
	fake := &fakeHost{goos: goosLinux, installed: []string{"tool", "apt"}}

	out, err := commandOn(fake).Uninstall(t.Context())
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
