package providers

import (
	"log"

	"github.com/aallbrig/allbctl/pkg/model"
	"github.com/aallbrig/allbctl/pkg/osagnostic"
)

// MacbookConfigurationProvider is the bootstrap configuration for macOS.
type MacbookConfigurationProvider struct{}

// githubAuthEnvVar is the environment variable the GitHub CLI reads an
// access token from. See https://cli.github.com/manual/gh_help_environment.
const githubAuthEnvVar = "GITHUB_TOKEN"

// GetConfiguration returns the macOS bootstrap configuration.
func (m MacbookConfigurationProvider) GetConfiguration() []model.IMachineConfiguration {
	home := osagnostic.NewOperatingSystem().HomeDirectoryPath

	return []model.IMachineConfiguration{
		expectedDirectories(home, "src", "bin"),
		requiredTools(
			osagnostic.NewInstallableCommand("git").
				SetMacOSPackage("git"),
			osagnostic.NewInstallableCommand("gh").
				SetMacOSPackage("gh"),
		),
		sshConfiguration(),
		model.MachineConfigurationGroup{
			GroupName: "Expected Environment Variables",
			Configs: []model.IMachineConfiguration{
				osagnostic.ExpectedEnvVar{
					Key: githubAuthEnvVar,
					OnInstall: func() error {
						log.Println("Read documentation: https://cli.github.com/manual/gh_help_environment")
						return nil
					},
					OnUninstall: func() error {
						log.Println("❌ It is up to the user to uninstall this environment variable")
						return nil
					},
				},
			},
		},
		dotfilesGroup(home),
		osagnostic.NewShellConfigTools(),
	}
}
