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

// ApplyConfiguration installs every configuration that does not
// already validate, in order. It returns the steps that failed to install
// (groups broken down to their members) and the combined output.
func (t MachineTweaker) ApplyConfiguration(ctx context.Context) ([]model.StepFailure, *bytes.Buffer) {
	out := bytes.NewBufferString("")
	failures := make([]model.StepFailure, 0, len(t.MachineConfiguration))

	for _, configuration := range t.MachineConfiguration {
		fmt.Fprintf(out, "Applying configuration: %s\n", configuration.Name())
		validateOut, validateErr := configuration.Validate(ctx)
		out.WriteString(validateOut.String() + "\n")
		if validateErr == nil {
			continue
		}

		installOut, err := configuration.Install(ctx)
		out.WriteString(installOut.String() + "\n")
		failures = append(failures, model.Failures(configuration.Name(), err)...)
	}

	return failures, out
}

// ConfigurationStatus validates every configuration without changing
// anything. It returns the steps that are not in place and a report with one
// section per configuration.
func (t MachineTweaker) ConfigurationStatus(ctx context.Context) ([]model.StepFailure, *bytes.Buffer) {
	out := bytes.NewBufferString("")
	failures := make([]model.StepFailure, 0, len(t.MachineConfiguration))

	for _, configuration := range t.MachineConfiguration {
		fmt.Fprintf(out, "%s\n-----\n", configuration.Name())
		validateOut, err := configuration.Validate(ctx)
		out.WriteString(validateOut.String() + "\n")

		failures = append(failures, model.Failures(configuration.Name(), err)...)
	}

	return failures, out
}

// ResetConfiguration uninstalls every configuration in reverse
// order. It returns the steps that failed to uninstall and the combined
// output. A step refusing to delete user data (for example
// osagnostic.ErrDirectoryNotEmpty) is reported here too; callers decide
// whether that is a failure.
func (t MachineTweaker) ResetConfiguration(ctx context.Context) ([]model.StepFailure, *bytes.Buffer) {
	out := bytes.NewBufferString("")
	failures := make([]model.StepFailure, 0, len(t.MachineConfiguration))

	for _, configuration := range slices.Backward(t.MachineConfiguration) {
		uninstallOut, err := configuration.Uninstall(ctx)
		out.WriteString(uninstallOut.String() + "\n")

		failures = append(failures, model.Failures(configuration.Name(), err)...)
	}

	return failures, out
}
