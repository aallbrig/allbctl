package computersetup

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"github.com/aallbrig/allbctl/pkg/model"
)

// MachineTweaker drives a list of machine configurations through their
// lifecycle and collects their output.
type MachineTweaker struct {
	MachineConfiguration []model.IMachineConfiguration
}

// NewMachineTweaker returns a MachineTweaker for configs.
func NewMachineTweaker(configs []model.IMachineConfiguration) *MachineTweaker {
	return &MachineTweaker{
		MachineConfiguration: configs,
	}
}

// ApplyConfiguration is ApplyConfigurationContext without cancellation.
// Prefer ApplyConfigurationContext wherever a context is available.
func (t MachineTweaker) ApplyConfiguration() ([]error, *bytes.Buffer) {
	return t.ApplyConfigurationContext(context.Background())
}

// ApplyConfigurationContext installs every configuration that does not
// already validate, in order. It returns the install errors and the
// combined output.
func (t MachineTweaker) ApplyConfigurationContext(ctx context.Context) ([]error, *bytes.Buffer) {
	out := bytes.NewBufferString("")
	var errs []error

	for _, configuration := range t.MachineConfiguration {
		fmt.Fprintf(out, "Applying configuration: %s\n", configuration.Name())
		validateOut, validateErr := configuration.Validate(ctx)
		out.WriteString(validateOut.String() + "\n")
		if validateErr == nil {
			continue
		}

		installOut, err := configuration.Install(ctx)
		out.WriteString(installOut.String() + "\n")
		if err != nil {
			errs = append(errs, err)
		}
	}

	return errs, out
}

// ConfigurationStatus is ConfigurationStatusContext without cancellation.
// Prefer ConfigurationStatusContext wherever a context is available.
func (t MachineTweaker) ConfigurationStatus() ([]error, *bytes.Buffer) {
	return t.ConfigurationStatusContext(context.Background())
}

// ConfigurationStatusContext validates every configuration without changing
// anything. It returns the validation errors and a report with one section
// per configuration.
func (t MachineTweaker) ConfigurationStatusContext(ctx context.Context) ([]error, *bytes.Buffer) {
	out := bytes.NewBufferString("")
	var errs []error

	for _, configuration := range t.MachineConfiguration {
		fmt.Fprintf(out, "%s\n-----\n", configuration.Name())
		validateOut, err := configuration.Validate(ctx)
		out.WriteString(validateOut.String() + "\n")

		if err != nil {
			errs = append(errs, err)
		}
	}

	return errs, out
}

// ResetConfiguration is ResetConfigurationContext without cancellation.
// Prefer ResetConfigurationContext wherever a context is available.
func (t MachineTweaker) ResetConfiguration() ([]error, *bytes.Buffer) {
	return t.ResetConfigurationContext(context.Background())
}

// ResetConfigurationContext uninstalls every configuration in reverse
// order. It returns the uninstall errors and the combined output.
func (t MachineTweaker) ResetConfigurationContext(ctx context.Context) ([]error, *bytes.Buffer) {
	out := bytes.NewBufferString("")
	var errs []error

	for _, configuration := range slices.Backward(t.MachineConfiguration) {
		uninstallOut, err := configuration.Uninstall(ctx)
		out.WriteString(uninstallOut.String() + "\n")

		if err != nil {
			errs = append(errs, err)
		}
	}

	return errs, out
}
