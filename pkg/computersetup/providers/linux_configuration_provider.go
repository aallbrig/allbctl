package providers

import (
	"github.com/aallbrig/allbctl/pkg/model"
	"github.com/aallbrig/allbctl/pkg/osagnostic"
)

// LinuxConfigurationProvider is the bootstrap configuration for Linux
// (including WSL).
type LinuxConfigurationProvider struct{}

// GetConfiguration returns the Linux bootstrap configuration.
func (l LinuxConfigurationProvider) GetConfiguration() []model.IMachineConfiguration {
	home := osagnostic.NewOperatingSystem().HomeDirectoryPath

	return []model.IMachineConfiguration{
		expectedDirectories(home, "src"),
		requiredTools(
			osagnostic.NewInstallableCommand("git").
				SetLinuxPackage("apt", "git").
				SetLinuxPackage("dnf", "git").
				SetLinuxPackage("yum", "git").
				SetLinuxPackage("pacman", "git").
				SetLinuxPackage("zypper", "git").
				SetLinuxPackage("apk", "git").
				SetLinuxPackage("generic", "git"),
			osagnostic.NewInstallableCommand("gh").
				SetLinuxPackage("apt", "gh").
				SetLinuxPackage("dnf", "gh").
				SetLinuxPackage("yum", "gh").
				SetLinuxPackage("pacman", "github-cli").
				SetLinuxPackage("zypper", "gh").
				SetLinuxPackage("apk", "github-cli").
				SetLinuxPackage("generic", "gh"),
		),
		sshConfiguration(),
		dotfilesGroup(home),
		osagnostic.NewShellConfigTools(),
	}
}
