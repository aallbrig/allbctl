package osagnostic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fatih/color"

	"github.com/aallbrig/allbctl/pkg/model"
)

// installTimeout bounds a single package-manager invocation. Package
// installs download and unpack, so they get far longer than a status probe.
const installTimeout = 30 * time.Minute

// genericPackageKey is the LinuxPackages key whose package name is tried
// with whichever package manager is present when none has its own entry.
const genericPackageKey = "generic"

// subcommandInstall is the install verb most package managers share.
const subcommandInstall = "install"

// packageManager describes how to install a package non-interactively.
type packageManager struct {
	// name is the executable looked up on PATH and the key used in an
	// InstallableCommand's package maps.
	name string
	// install is the full argument vector up to, but excluding, the package.
	install []string
}

// Package managers in order of preference. Commands run with an empty
// stdin, so each one carries whatever flag makes it non-interactive.
var (
	linuxPackageManagers = []packageManager{
		{name: "apt", install: []string{"apt", subcommandInstall, "-y"}},
		{name: "dnf", install: []string{"dnf", subcommandInstall, "-y"}},
		{name: "yum", install: []string{"yum", subcommandInstall, "-y"}},
		{name: "pacman", install: []string{"pacman", "-S", "--noconfirm"}},
		{name: "zypper", install: []string{"zypper", "--non-interactive", subcommandInstall}},
		{name: "apk", install: []string{"apk", "add"}},
	}
	homebrew               = packageManager{name: "brew", install: []string{"brew", subcommandInstall}}
	windowsPackageManagers = []packageManager{
		// --accept-source-agreements avoids winget's first-run prompt.
		{name: "winget", install: []string{"winget", subcommandInstall, "--accept-source-agreements"}},
		{name: "choco", install: []string{"choco", subcommandInstall}},
		{name: "scoop", install: []string{"scoop", subcommandInstall}},
	}
)

// InstallableCommand is a command-line tool that should be on PATH, along
// with the package that provides it under each supported package manager.
type InstallableCommand struct {
	CommandName     string
	LinuxPackages   map[string]string // package manager -> package name
	MacOSPackage    string            // homebrew package name
	WindowsPackages map[string]string // package manager -> package name

	host host
}

// NewInstallableCommand returns an InstallableCommand with no packages
// configured; chain the Set*Package methods to add them.
func NewInstallableCommand(commandName string) *InstallableCommand {
	return &InstallableCommand{
		CommandName:     commandName,
		LinuxPackages:   make(map[string]string),
		MacOSPackage:    "",
		WindowsPackages: make(map[string]string),
		host:            defaultHost(),
	}
}

// SetLinuxPackage records the package that provides the command under the
// given Linux package manager ("apt", "dnf", ..., or "generic").
func (i *InstallableCommand) SetLinuxPackage(packageManager, packageName string) *InstallableCommand {
	i.LinuxPackages[packageManager] = packageName
	return i
}

// SetMacOSPackage records the Homebrew package that provides the command.
func (i *InstallableCommand) SetMacOSPackage(packageName string) *InstallableCommand {
	i.MacOSPackage = packageName
	return i
}

// SetWindowsPackage records the package that provides the command under the
// given Windows package manager ("winget", "choco" or "scoop").
func (i *InstallableCommand) SetWindowsPackage(packageManager, packageName string) *InstallableCommand {
	i.WindowsPackages[packageManager] = packageName
	return i
}

// Name returns a label that includes the command name.
func (i InstallableCommand) Name() string {
	return "Installable Command: " + i.CommandName
}

// errCommandNotFound is read after the step's name, which carries the
// command: "Installable Command: gh: not found on PATH".
var errCommandNotFound = errors.New("not found on PATH")

// Validate reports whether the command is on PATH.
func (i InstallableCommand) Validate(_ context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	var err error

	if i.host.orDefault().lookPath(i.CommandName) {
		paint(out, color.FgGreen, "INSTALLED")
	} else {
		paint(out, color.FgRed, "NOT FOUND")
		err = errCommandNotFound
	}
	fmt.Fprintf(out, " %s", i.CommandName)

	return out, err
}

// Install installs the command with the first available package manager
// that has a package configured. It does nothing when the command is
// already on PATH.
func (i InstallableCommand) Install(ctx context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	h := i.host.orDefault()

	if h.lookPath(i.CommandName) {
		paint(out, color.FgGreen, "✅ Already installed")
		fmt.Fprintf(out, " %s\n", i.CommandName)
		return out, nil
	}

	fmt.Fprintf(out, "Installing %s...\n", i.CommandName)

	switch h.goos {
	case goosLinux:
		return out, i.installOnLinux(ctx, h, out)
	case goosDarwin:
		return out, i.installOnMacOS(ctx, h, out)
	case goosWindows:
		return out, i.installOnWindows(ctx, h, out)
	default:
		fmt.Fprintf(out, "❌ Unsupported OS: %s\n", h.goos)
		return out, fmt.Errorf("unsupported operating system: %s", h.goos)
	}
}

func (i InstallableCommand) installOnLinux(ctx context.Context, h host, out *bytes.Buffer) error {
	// Prefer a manager that has its own package name configured.
	for _, pm := range linuxPackageManagers {
		if packageName, configured := i.LinuxPackages[pm.name]; configured && h.lookPath(pm.name) {
			return i.installWithPackageManager(ctx, h, out, pm, packageName)
		}
	}

	// Otherwise fall back to the generic name with whatever is installed.
	if genericPackage, configured := i.LinuxPackages[genericPackageKey]; configured {
		for _, pm := range linuxPackageManagers {
			if h.lookPath(pm.name) {
				return i.installWithPackageManager(ctx, h, out, pm, genericPackage)
			}
		}
	}

	return i.cannotInstall(h, out, "Linux", linuxPackageManagers)
}

// cannotInstall reports that none of the platform's package managers can
// install the command, as a manual step: nothing was attempted. Either no
// manager is on PATH, or the ones that are have no package configured.
func (i InstallableCommand) cannotInstall(h host, out *bytes.Buffer, platform string, managers []packageManager) error {
	names := make([]string, 0, len(managers))
	anyPresent := false
	for _, pm := range managers {
		names = append(names, pm.name)
		anyPresent = anyPresent || h.lookPath(pm.name)
	}
	if anyPresent {
		return i.manualStep(out, "No package configured for "+i.CommandName,
			fmt.Sprintf("install %s yourself: allbctl does not know its %s package", i.CommandName, platform))
	}
	return i.manualStep(out, "No supported package manager found for "+platform,
		fmt.Sprintf("install %s yourself: none of %s is on PATH", i.CommandName, strings.Join(names, ", ")))
}

// manualStep reports why allbctl cannot install the command and returns
// the model.ManualStepError that tells the user what to do instead.
func (i InstallableCommand) manualStep(out *bytes.Buffer, reason, instruction string) error {
	fmt.Fprintf(out, "⚠️  %s; nothing was installed. To install %s, %s\n", reason, i.CommandName, instruction)
	return model.NewManualStep(instruction)
}

func (i InstallableCommand) installOnMacOS(ctx context.Context, h host, out *bytes.Buffer) error {
	if i.MacOSPackage == "" {
		return i.manualStep(out, "No package configured for "+i.CommandName,
			fmt.Sprintf("install %s yourself: allbctl does not know its Homebrew package", i.CommandName))
	}

	if h.lookPath(homebrew.name) {
		return i.installWithPackageManager(ctx, h, out, homebrew, i.MacOSPackage)
	}

	return i.manualStep(out, "Homebrew not found",
		"install Homebrew (https://brew.sh/), then run: "+strings.Join(append(homebrew.install, i.MacOSPackage), " "))
}

func (i InstallableCommand) installOnWindows(ctx context.Context, h host, out *bytes.Buffer) error {
	for _, pm := range windowsPackageManagers {
		if packageName, configured := i.WindowsPackages[pm.name]; configured && h.lookPath(pm.name) {
			return i.installWithPackageManager(ctx, h, out, pm, packageName)
		}
	}

	return i.cannotInstall(h, out, "Windows", windowsPackageManagers)
}

func (i InstallableCommand) installWithPackageManager(
	ctx context.Context, h host, out *bytes.Buffer, pm packageManager, packageName string,
) error {
	argv, err := h.privileged(ctx, append(append([]string{}, pm.install...), packageName))
	if err != nil {
		instruction, _ := model.ManualInstruction(err)
		return i.manualStep(out, "Needs root privileges", instruction)
	}
	fmt.Fprintf(out, "Using: %s\n", strings.Join(argv, " "))

	if h.goos == goosWindows {
		// choco and scoop are batch/PowerShell shims, which only cmd.exe
		// can launch. Arguments are still passed as a vector, not a string.
		argv = append([]string{"cmd", "/c"}, argv...)
	}

	output, err := h.run(ctx, installTimeout, argv[0], argv[1:]...)
	out.Write(output)

	if err != nil {
		paint(out, color.FgRed, fmt.Sprintf("❌ Failed to install %s\n", i.CommandName))
		return err
	}

	paint(out, color.FgGreen, fmt.Sprintf("✅ Successfully installed %s\n", i.CommandName))
	return nil
}

// sudoProbeTimeout bounds `sudo -n true`, which answers at once.
const sudoProbeTimeout = 5 * time.Second

// privileged returns the command line that runs a system package manager
// with the privileges it needs.
//
// Linux package managers must run as root. As root, argv is returned as
// is. Otherwise it is run through `sudo -n`, but only when sudo will not
// ask for a password: commands run with an empty stdin, so a prompt could
// only fail. When neither is possible nothing is attempted and the result
// is a model.ManualStepError carrying the command for the user to run.
//
// Homebrew and the Windows package managers install per user (Homebrew
// refuses to run as root), so other systems are left alone.
func (h host) privileged(ctx context.Context, argv []string) ([]string, error) {
	if h.goos != goosLinux || h.euid() == 0 {
		return argv, nil
	}

	command := strings.Join(argv, " ")
	if !h.lookPath(sudoBinary) {
		return nil, model.NewManualStep("run as root: " + command)
	}
	// -n: fail instead of prompting. `true` succeeds exactly when sudo
	// would run a command without asking.
	if _, err := h.run(ctx, sudoProbeTimeout, sudoBinary, "-n", "true"); err != nil {
		return nil, model.NewManualStep("run: sudo " + command)
	}
	return append([]string{sudoBinary, "-n"}, argv...), nil
}

const sudoBinary = "sudo"

// Uninstall only explains that tools are not removed automatically.
func (i InstallableCommand) Uninstall(_ context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	fmt.Fprintf(out, "❌ Cannot auto-uninstall %s - please uninstall manually\n", i.CommandName)
	return out, nil
}
