// Package providers defines the bootstrap configuration for each supported
// operating system: the directories, tools, SSH registration and dotfiles a
// freshly set-up workstation is expected to have.
package providers

import (
	"path/filepath"

	"github.com/aallbrig/allbctl/pkg/computersetup/dotfiles"
	"github.com/aallbrig/allbctl/pkg/model"
	"github.com/aallbrig/allbctl/pkg/osagnostic"
)

const (
	dotfilesRepoURL       = "https://github.com/aallbrig/dotfiles"
	dotfilesInstallScript = "./fresh.sh"
)

// expectedDirectories is the group of directories expected directly under
// the user's home directory.
func expectedDirectories(home string, names ...string) model.MachineConfigurationGroup {
	configs := make([]model.IMachineConfiguration, 0, len(names))
	for _, name := range names {
		configs = append(configs, osagnostic.NewExpectedDirectory(filepath.Join(home, name)))
	}
	return model.MachineConfigurationGroup{
		GroupName: "Expected Directories",
		Configs:   configs,
	}
}

// requiredTools is the group of command-line tools that must be installed.
func requiredTools(tools ...*osagnostic.InstallableCommand) model.MachineConfigurationGroup {
	configs := make([]model.IMachineConfiguration, 0, len(tools))
	for _, tool := range tools {
		configs = append(configs, tool)
	}
	return model.MachineConfigurationGroup{
		GroupName: "Required Tools",
		Configs:   configs,
	}
}

// sshConfiguration is the group that registers the user's SSH key with
// GitHub.
func sshConfiguration() model.MachineConfigurationGroup {
	return model.MachineConfigurationGroup{
		GroupName: "SSH Configuration",
		Configs: []model.IMachineConfiguration{
			osagnostic.NewSSHKeyGitHubRegistration(),
		},
	}
}

// dotfilesGroup is the group that clones and applies the dotfiles
// repository under ~/src/dotfiles.
func dotfilesGroup(home string) model.MachineConfigurationGroup {
	return model.MachineConfigurationGroup{
		GroupName: "Dotfiles",
		Configs: []model.IMachineConfiguration{
			dotfiles.NewSetup(
				dotfilesRepoURL,
				filepath.Join(home, "src", "dotfiles"),
				dotfilesInstallScript,
			),
		},
	}
}
