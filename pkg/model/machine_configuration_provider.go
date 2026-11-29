package model

// IMachineConfigurationProvider supplies the ordered list of configurations
// that make up a bootstrapped workstation for one operating system.
type IMachineConfigurationProvider interface {
	GetConfiguration() []IMachineConfiguration
}
