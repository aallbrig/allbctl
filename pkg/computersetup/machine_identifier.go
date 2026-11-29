// Package computersetup applies, reports on and resets the workstation
// bootstrap configuration for the operating system allbctl is running on.
package computersetup

import (
	"runtime"

	"github.com/aallbrig/allbctl/pkg/computersetup/providers"
	"github.com/aallbrig/allbctl/pkg/model"
)

const (
	sshConfigurationGroupName = "SSH Configuration"
	sshKeyRegistrationName    = "SSH Key GitHub Registration"
)

// MachineIdentifier maps an operating system to its bootstrap configuration.
type MachineIdentifier struct{}

// ConfigurationProviderForOperatingSystem returns the provider for a
// runtime.GOOS value, or nil when the operating system is not supported.
func (m MachineIdentifier) ConfigurationProviderForOperatingSystem(os string) model.IMachineConfigurationProvider {
	switch os {
	case "windows":
		return providers.WindowsConfigurationProvider{}
	case "darwin":
		return providers.MacbookConfigurationProvider{}
	case "linux":
		return providers.LinuxConfigurationProvider{}
	default:
		return nil
	}
}

// GetCurrentOperatingSystem returns runtime.GOOS.
func (m MachineIdentifier) GetCurrentOperatingSystem() string {
	return runtime.GOOS
}

// FilterOutSSHKeyRegistration removes SSH key registration from a
// configuration list: the whole "SSH Configuration" group, and the
// registration itself wherever else it appears. Groups left empty by the
// filter are dropped.
func FilterOutSSHKeyRegistration(configs []model.IMachineConfiguration) []model.IMachineConfiguration {
	var filtered []model.IMachineConfiguration
	for _, config := range configs {
		group, isGroup := config.(model.MachineConfigurationGroup)
		if !isGroup {
			if config.Name() != sshKeyRegistrationName {
				filtered = append(filtered, config)
			}
			continue
		}

		if group.GroupName == sshConfigurationGroupName {
			continue
		}

		var members []model.IMachineConfiguration
		for _, member := range group.Configs {
			if member.Name() != sshKeyRegistrationName {
				members = append(members, member)
			}
		}
		if len(members) > 0 {
			group.Configs = members
			filtered = append(filtered, group)
		}
	}
	return filtered
}
