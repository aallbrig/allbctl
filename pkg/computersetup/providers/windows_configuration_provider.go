package providers

import (
	"github.com/aallbrig/allbctl/pkg/model"
	"github.com/aallbrig/allbctl/pkg/osagnostic"
)

// WindowsConfigurationProvider is the bootstrap configuration for Windows.
type WindowsConfigurationProvider struct{}

// GetConfiguration returns the Windows bootstrap configuration.
func (w WindowsConfigurationProvider) GetConfiguration() []model.IMachineConfiguration {
	home := osagnostic.NewOperatingSystem().HomeDirectoryPath

	return []model.IMachineConfiguration{
		expectedDirectories(home, "src"),
		requiredTools(
			osagnostic.NewInstallableCommand("git").
				SetWindowsPackage("winget", "Git.Git").
				SetWindowsPackage("choco", "git").
				SetWindowsPackage("scoop", "git"),
			osagnostic.NewInstallableCommand("gh").
				SetWindowsPackage("winget", "GitHub.cli").
				SetWindowsPackage("choco", "gh").
				SetWindowsPackage("scoop", "gh"),
		),
		sshConfiguration(),
		dotfilesGroup(home),
		osagnostic.NewShellConfigTools(),
	}
}
