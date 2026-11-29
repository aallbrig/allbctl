// Package cmd implements the allbctl command-line interface: the root
// command and every subcommand under it.
package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	computerSetup "github.com/aallbrig/allbctl/pkg/computersetup"
	"github.com/aallbrig/allbctl/pkg/model"
	"github.com/aallbrig/allbctl/pkg/osagnostic"
	"github.com/aallbrig/allbctl/pkg/outputschema"
	"github.com/aallbrig/allbctl/pkg/status"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

var (
	registerSSHKeys bool
)

// BootstrapCmd represents the bootstrap command and its subcommands.
var BootstrapCmd = &cobra.Command{
	Use: "bootstrap",
	Aliases: []string{
		"bs",
	},
	Short: "Manage workstation bootstrap configuration",
	Long: `Manage workstation bootstrap configuration including directories, tools, SSH keys, and dotfiles.

Available subcommands:
  status - Check current bootstrap status
  install - Apply bootstrap configuration to setup this machine
  reset - Reset bootstrap configuration`,
	Args: noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return cmd.Help()
	},
}

var bootstrapStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Check workstation bootstrap status",
	Long: `Check the status of workstation bootstrap configuration including directories, tools, SSH keys, and dotfiles.

This is a check: it exits 0 only when the machine is fully configured, and
1 (listing what is missing on stderr) when it is not.`,
	Args: noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := commandContext(cmd)

		osName, configs, err := bootstrapConfiguration()
		if err != nil {
			return err
		}
		telemetry.Logger.InfoContext(ctx, "bootstrap.status",
			"os", osName,
			"config_count", len(configs),
		)
		if jsonRequested() {
			sections := inspectBootstrap(ctx, configs)
			data := bootstrapStatusData(osName, sections)
			if err := emitJSON(cmd, outputschema.KindBootstrapStatus, &data); err != nil {
				return err
			}
			// Still a check: the document says what is missing, and so do
			// the exit code and stderr.
			return stepFailuresError(bootstrapNotConfigured, bootstrapFailures(sections))
		}
		return runBootstrapStatus(ctx, configs)
	},
}

var bootstrapInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Install and configure workstation bootstrap",
	Long: `Install and configure workstation bootstrap including directories, tools, SSH keys, and dotfiles.

By default, SSH key generation and GitHub registration are SKIPPED.
Use --register-ssh-keys flag to enable SSH key generation and GitHub registration.

Every step is attempted even when an earlier one fails. Exits 1, listing the
failed steps on stderr, when any step failed.

A step allbctl cannot carry out itself is listed under "Manual steps
required" with what to do, and does not affect the exit code: a tool named
in a shell start-up file (allbctl does not know which package provides it),
or a system package on Linux that needs root when allbctl is not root and
sudo would ask for a password. allbctl never prompts for a password: it uses
"sudo -n" when that works and otherwise prints the command to run.`,
	Args: noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := commandContext(cmd)

		osName, configs, err := bootstrapConfiguration()
		if err != nil {
			return err
		}
		// SSH key registration only happens when asked for.
		if !registerSSHKeys {
			configs = computerSetup.FilterOutSSHKeyRegistration(configs)
		}

		telemetry.Logger.InfoContext(ctx, "bootstrap.install.start",
			"os", osName,
			"register_ssh_keys", registerSSHKeys,
			"config_count", len(configs),
		)
		err = runBootstrapInstall(ctx, configs)
		telemetry.Logger.InfoContext(ctx, "bootstrap.install.finish",
			"os", osName,
			"config_count", len(configs),
			"success", err == nil,
		)
		return err
	},
}

var bootstrapResetCmd = &cobra.Command{
	Use:   "reset",
	Short: "Reset workstation bootstrap configuration",
	Long: `Reset workstation bootstrap configuration, removing directories, tools, SSH keys, and dotfiles.

A directory that still has contents is never deleted: it is reported as
"left untouched (not empty)". That is the safety working, not a failure, so
it does not affect the exit code. Exits 1, listing the failed steps on
stderr, when any other step failed.`,
	Args: noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := commandContext(cmd)

		osName, configs, err := bootstrapConfiguration()
		if err != nil {
			return err
		}

		systemInfo := bytes.NewBufferString("System Info\n-----\n")
		if infoErr := status.SystemInfo(systemInfo); infoErr != nil {
			return fmt.Errorf("identifying the operating system: %w", infoErr)
		}
		fmt.Println(systemInfo.String())

		telemetry.Logger.InfoContext(ctx, "bootstrap.reset.start", "os", osName)
		err = runBootstrapReset(ctx, configs)
		telemetry.Logger.InfoContext(ctx, "bootstrap.reset.finish", "os", osName, "success", err == nil)
		return err
	},
}

// bootstrapConfiguration returns the bootstrap configuration for the
// operating system allbctl is running on.
func bootstrapConfiguration() (osName string, configs []model.IMachineConfiguration, err error) {
	osName = osagnostic.NewOperatingSystem().Name
	provider := computerSetup.MachineIdentifier{}.ConfigurationProviderForOperatingSystem(osName)
	if provider == nil {
		return osName, nil, fmt.Errorf("no bootstrap configuration for operating system %q", osName)
	}
	return osName, provider.GetConfiguration(), nil
}

// runBootstrapStatus prints the state of every configuration without
// changing anything. It returns an error naming the configurations that are
// not in place, so that `bootstrap status` can be used as a check.
func runBootstrapStatus(ctx context.Context, configs []model.IMachineConfiguration) error {
	failures, out := computerSetup.NewMachineTweaker(configs).ConfigurationStatus(ctx)

	fmt.Println("Workstation Bootstrap Status:")
	fmt.Println()
	for line := range strings.SplitSeq(out.String(), "\n") {
		if line != "" {
			fmt.Printf("  %s\n", line)
		}
	}

	return stepFailuresError(bootstrapNotConfigured, failures)
}

// runBootstrapInstall applies every configuration that is not in place yet
// and returns an error naming the steps that failed.
func runBootstrapInstall(ctx context.Context, configs []model.IMachineConfiguration) error {
	failures, out := computerSetup.NewMachineTweaker(configs).ApplyConfiguration(ctx)
	fmt.Print(out.String())

	outcome := classifyInstallFailures(failures)
	for _, notice := range outcome.notices() {
		fmt.Println(notice)
	}

	return stepFailuresError("bootstrap install failed for", outcome.failed)
}

// installOutcome sorts the steps an install did not complete into what
// matters to the exit code and what does not.
type installOutcome struct {
	// manual are steps allbctl cannot carry out (see
	// model.ManualStepError). Nothing was attempted, so nothing failed;
	// they are reported with what the user has to do.
	manual []model.StepFailure
	// failed are steps that were attempted and did not succeed.
	failed []model.StepFailure
}

func classifyInstallFailures(failures []model.StepFailure) installOutcome {
	var outcome installOutcome
	for _, failure := range failures {
		if model.IsManualStep(failure.Err) {
			outcome.manual = append(outcome.manual, failure)
			continue
		}
		outcome.failed = append(outcome.failed, failure)
	}
	return outcome
}

// notices returns a heading and one line per manual step, or nothing when
// there are none.
func (o installOutcome) notices() []string {
	if len(o.manual) == 0 {
		return nil
	}
	lines := []string{"Manual steps required:"}
	for _, step := range o.manual {
		if instruction, ok := model.ManualInstruction(step.Err); ok {
			lines = append(lines, fmt.Sprintf("  - %s: %s", step.Step, instruction))
		}
	}
	return lines
}

// runBootstrapReset uninstalls every configuration and returns an error
// naming the steps that failed. Steps that refused to delete user data are
// printed as notices and are not failures.
func runBootstrapReset(ctx context.Context, configs []model.IMachineConfiguration) error {
	failures, out := computerSetup.NewMachineTweaker(configs).ResetConfiguration(ctx)
	fmt.Print(out.String())

	outcome := classifyResetFailures(failures)
	for _, notice := range outcome.notices() {
		fmt.Println(notice)
	}

	return stepFailuresError("bootstrap reset failed for", outcome.failed)
}

// resetOutcome sorts what a reset could not undo into what matters to the
// exit code and what does not.
type resetOutcome struct {
	// leftUntouched are steps that deliberately kept user data: a
	// non-empty directory is never deleted. This is the safety working, so
	// it is reported but is not a failure.
	leftUntouched []model.StepFailure
	// failed are steps that should have been undone and were not.
	failed []model.StepFailure
}

func classifyResetFailures(failures []model.StepFailure) resetOutcome {
	var outcome resetOutcome
	for _, failure := range failures {
		if errors.Is(failure.Err, osagnostic.ErrDirectoryNotEmpty) {
			outcome.leftUntouched = append(outcome.leftUntouched, failure)
			continue
		}
		outcome.failed = append(outcome.failed, failure)
	}
	return outcome
}

// notices returns one line per step that was left untouched.
func (o resetOutcome) notices() []string {
	lines := make([]string, 0, len(o.leftUntouched))
	for _, kept := range o.leftUntouched {
		lines = append(lines, kept.Step+": left untouched (not empty)")
	}
	return lines
}

// stepFailuresError returns nil when nothing failed, otherwise an error that
// starts with summary and lists every failed step with its cause.
func stepFailuresError(summary string, failures []model.StepFailure) error {
	if len(failures) == 0 {
		return nil
	}

	var message strings.Builder
	message.WriteString(summary + ":")
	for _, failure := range failures {
		fmt.Fprintf(&message, "\n  - %s: %v", failure.Step, failure.Err)
	}
	return errors.New(message.String())
}

func init() {
	addOutputFlag(bootstrapStatusCmd.Flags())
	BootstrapCmd.AddCommand(bootstrapStatusCmd)
	BootstrapCmd.AddCommand(bootstrapInstallCmd)
	BootstrapCmd.AddCommand(bootstrapResetCmd)

	// Add flags to install command
	bootstrapInstallCmd.Flags().BoolVar(&registerSSHKeys, "register-ssh-keys", false,
		"Generate SSH keys and register with GitHub (requires gh CLI)")
}
