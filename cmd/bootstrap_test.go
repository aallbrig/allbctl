package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/aallbrig/allbctl/pkg/model"
	"github.com/aallbrig/allbctl/pkg/osagnostic"
)

// fakeStep is a bootstrap configuration with canned results. It never
// touches the machine; calls records the lifecycle methods invoked on it.
type fakeStep struct {
	name         string
	validateErr  error
	installErr   error
	uninstallErr error
	calls        *[]string
}

func (f fakeStep) record(call string) {
	if f.calls != nil {
		*f.calls = append(*f.calls, f.name+"."+call)
	}
}

func (f fakeStep) Name() string { return f.name }

func (f fakeStep) Validate(context.Context) (*bytes.Buffer, error) {
	f.record("validate")
	return bytes.NewBufferString("checked " + f.name), f.validateErr
}

func (f fakeStep) Install(context.Context) (*bytes.Buffer, error) {
	f.record("install")
	return bytes.NewBufferString("installed " + f.name), f.installErr
}

func (f fakeStep) Uninstall(context.Context) (*bytes.Buffer, error) {
	f.record("uninstall")
	return bytes.NewBufferString("uninstalled " + f.name), f.uninstallErr
}

var errFakeStep = errors.New("fake step failure")

// ---------------------------------------------------------------------------
// Command registration
// ---------------------------------------------------------------------------

func TestBootstrapCmdRegistered(t *testing.T) {
	if BootstrapCmd == nil {
		t.Fatal("BootstrapCmd is nil")
	}
	if BootstrapCmd.Use != "bootstrap" {
		t.Errorf("BootstrapCmd.Use = %q, want %q", BootstrapCmd.Use, "bootstrap")
	}
	if !slices.Contains(BootstrapCmd.Aliases, "bs") {
		t.Errorf("BootstrapCmd.Aliases = %v, want to contain %q", BootstrapCmd.Aliases, "bs")
	}
}

func TestBootstrapSubcommandsReturnErrors(t *testing.T) {
	want := []string{"status", "install", "reset"}
	registered := make(map[string]*cobra.Command)
	for _, sub := range BootstrapCmd.Commands() {
		registered[sub.Name()] = sub
	}
	for _, name := range want {
		sub, ok := registered[name]
		if !ok {
			t.Errorf("bootstrap subcommand %q not registered", name)
			continue
		}
		// Run (as opposed to RunE) cannot report failure through the exit code.
		if sub.RunE == nil || sub.Run != nil {
			t.Errorf("bootstrap %s must use RunE so its failures reach the exit code", name)
		}
	}
}

func TestBootstrapInstallFlagRegistered(t *testing.T) {
	if bootstrapInstallCmd.Flags().Lookup("register-ssh-keys") == nil {
		t.Error("bootstrap install --register-ssh-keys flag not registered")
	}
}

// ---------------------------------------------------------------------------
// bootstrap status
// ---------------------------------------------------------------------------

func TestBootstrapStatus_FullyConfiguredSucceeds(t *testing.T) {
	var calls []string
	var err error
	output := captureOutput(func() {
		err = runBootstrapStatus(t.Context(), []model.IMachineConfiguration{
			fakeStep{name: "tools", calls: &calls},
		})
	})

	if err != nil {
		t.Errorf("error = %v, want nil when every configuration is in place", err)
	}
	if !strings.Contains(output, "Workstation Bootstrap Status:") || !strings.Contains(output, "  checked tools") {
		t.Errorf("output is missing the indented report:\n%s", output)
	}
	if want := []string{"tools.validate"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v, want %v (status must only validate)", calls, want)
	}
}

func TestBootstrapStatus_FailsWhenNotFullyConfigured(t *testing.T) {
	var err error
	output := captureOutput(func() {
		err = runBootstrapStatus(t.Context(), []model.IMachineConfiguration{
			fakeStep{name: "tools"},
			model.MachineConfigurationGroup{
				GroupName: "Directories",
				Configs:   []model.IMachineConfiguration{fakeStep{name: "src dir", validateErr: errFakeStep}},
			},
		})
	})

	if err == nil {
		t.Fatal("error = nil, want a failure: status is a check and the machine is not configured")
	}
	for _, want := range []string{"not fully configured", "src dir", errFakeStep.Error()} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "tools") {
		t.Errorf("error %q names a configuration that is in place", err)
	}
	if !strings.Contains(output, "checked src dir") {
		t.Errorf("the report must still be printed when the check fails:\n%s", output)
	}
}

// ---------------------------------------------------------------------------
// bootstrap install
// ---------------------------------------------------------------------------

func TestBootstrapInstall_ContinuesPastAFailureAndListsIt(t *testing.T) {
	var calls []string
	missing := errors.New("missing")
	var err error
	captureOutput(func() {
		err = runBootstrapInstall(t.Context(), []model.IMachineConfiguration{
			fakeStep{name: "stuck", validateErr: missing, installErr: errFakeStep, calls: &calls},
			fakeStep{name: "later", validateErr: missing, calls: &calls},
		})
	})

	if !slices.Contains(calls, "later.install") {
		t.Errorf("calls = %v: a failed step must not stop the remaining steps", calls)
	}
	if err == nil {
		t.Fatal("error = nil, want a failure naming the failed step")
	}
	if !strings.Contains(err.Error(), "stuck") || strings.Contains(err.Error(), "later") {
		t.Errorf("error %q must list exactly the failed step \"stuck\"", err)
	}
}

func TestBootstrapInstall_SucceedsWhenEveryStepDoes(t *testing.T) {
	var err error
	captureOutput(func() {
		err = runBootstrapInstall(t.Context(), []model.IMachineConfiguration{
			fakeStep{name: "present"},
			fakeStep{name: "absent", validateErr: errors.New("missing")},
		})
	})
	if err != nil {
		t.Errorf("error = %v, want nil", err)
	}
}

// TestBootstrapInstall_ManualStepsAreNoticesNotFailures is the regression
// test for `bootstrap install` exiting 1 whenever a tool named in a shell
// start-up file was missing, although it never could install those.
func TestBootstrapInstall_ManualStepsAreNoticesNotFailures(t *testing.T) {
	missing := errors.New("missing")
	manual := model.NewManualStep("install direnv, fzf with your package manager")

	var err error
	out := captureOutput(func() {
		err = runBootstrapInstall(t.Context(), []model.IMachineConfiguration{
			fakeStep{name: "installable", validateErr: missing},
			fakeStep{name: "Shell Config Tools", validateErr: missing, installErr: manual},
		})
	})

	if err != nil {
		t.Errorf("error = %v, want nil: nothing that could be installed failed", err)
	}
	want := "Manual steps required:\n  - Shell Config Tools: install direnv, fzf with your package manager\n"
	if !strings.Contains(out, want) {
		t.Errorf("output does not list the manual step:\n%s\nwant it to contain:\n%s", out, want)
	}
}

func TestBootstrapInstall_RealFailuresStillFailNextToManualSteps(t *testing.T) {
	missing := errors.New("missing")

	var err error
	out := captureOutput(func() {
		err = runBootstrapInstall(t.Context(), []model.IMachineConfiguration{
			model.MachineConfigurationGroup{GroupName: "Required Tools", Configs: []model.IMachineConfiguration{
				fakeStep{name: "gh", validateErr: missing, installErr: model.NewManualStep("run: sudo apt install -y gh")},
				fakeStep{name: "git", validateErr: missing, installErr: errFakeStep},
			}},
		})
	})

	if err == nil {
		t.Fatal("error = nil, want the failed install reported")
	}
	if !strings.Contains(err.Error(), "git") || strings.Contains(err.Error(), "gh:") {
		t.Errorf("error %q must list exactly the failed step \"git\"", err)
	}
	if !strings.Contains(out, "  - gh: run: sudo apt install -y gh\n") {
		t.Errorf("output does not list the manual step:\n%s", out)
	}
}

func TestClassifyInstallFailures(t *testing.T) {
	outcome := classifyInstallFailures([]model.StepFailure{
		{Step: "a", Err: errFakeStep},
		{Step: "b", Err: fmt.Errorf("wrapped: %w", model.NewManualStep("do the thing"))},
	})

	if len(outcome.failed) != 1 || outcome.failed[0].Step != "a" {
		t.Errorf("failed = %v, want only step a", outcome.failed)
	}
	if got := outcome.notices(); !slices.Equal(got, []string{"Manual steps required:", "  - b: do the thing"}) {
		t.Errorf("notices() = %q", got)
	}
	if got := classifyInstallFailures(nil).notices(); len(got) != 0 {
		t.Errorf("notices() with nothing manual = %q, want none", got)
	}
}

// ---------------------------------------------------------------------------
// bootstrap reset
// ---------------------------------------------------------------------------

func TestClassifyResetFailures(t *testing.T) {
	notEmpty := fmt.Errorf("/home/example/src: %w (left untouched)", osagnostic.ErrDirectoryNotEmpty)

	testCases := []struct {
		name          string
		failures      []model.StepFailure
		wantUntouched []string
		wantFailed    []string
	}{
		{name: "nothing went wrong"},
		{
			name:          "a non-empty directory is the safety working, not a failure",
			failures:      []model.StepFailure{{Step: "src", Err: notEmpty}},
			wantUntouched: []string{"src"},
		},
		{
			name:       "any other error is a failure",
			failures:   []model.StepFailure{{Step: "dotfiles", Err: errFakeStep}},
			wantFailed: []string{"dotfiles"},
		},
		{
			name: "each step is classified on its own",
			failures: []model.StepFailure{
				{Step: "dotfiles", Err: errFakeStep},
				{Step: "src", Err: notEmpty},
				{Step: "bin", Err: os.ErrPermission},
			},
			wantUntouched: []string{"src"},
			wantFailed:    []string{"dotfiles", "bin"},
		},
	}

	stepNames := func(failures []model.StepFailure) []string {
		names := make([]string, 0, len(failures))
		for _, failure := range failures {
			names = append(names, failure.Step)
		}
		return names
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			outcome := classifyResetFailures(tc.failures)

			if got := stepNames(outcome.leftUntouched); !slices.Equal(got, tc.wantUntouched) {
				t.Errorf("left untouched = %v, want %v", got, tc.wantUntouched)
			}
			if got := stepNames(outcome.failed); !slices.Equal(got, tc.wantFailed) {
				t.Errorf("failed = %v, want %v", got, tc.wantFailed)
			}
			if got := len(outcome.notices()); got != len(tc.wantUntouched) {
				t.Errorf("%d notices, want one per untouched step (%d)", got, len(tc.wantUntouched))
			}
		})
	}
}

func TestStepFailuresError(t *testing.T) {
	if err := stepFailuresError("summary", nil); err != nil {
		t.Errorf("no failures must be no error, got %v", err)
	}

	err := stepFailuresError("bootstrap reset failed for", []model.StepFailure{
		{Step: "dotfiles", Err: errFakeStep},
		{Step: "git", Err: os.ErrPermission},
	})
	want := "bootstrap reset failed for:\n  - dotfiles: fake step failure\n  - git: permission denied"
	if err == nil || err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}

// A real ExpectedDirectory, but only ever under t.TempDir.
func TestBootstrapReset_KeepsNonEmptyDirectoriesAndSucceeds(t *testing.T) {
	root := t.TempDir()
	kept := filepath.Join(root, "src")
	removed := filepath.Join(root, "bin")
	for _, dir := range []string{kept, removed} {
		if err := os.Mkdir(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	work := filepath.Join(kept, "work.txt")
	if err := os.WriteFile(work, []byte("irreplaceable"), 0o600); err != nil {
		t.Fatal(err)
	}

	var err error
	output := captureOutput(func() {
		err = runBootstrapReset(t.Context(), []model.IMachineConfiguration{
			model.MachineConfigurationGroup{
				GroupName: "Expected Directories",
				Configs: []model.IMachineConfiguration{
					osagnostic.NewExpectedDirectory(kept),
					osagnostic.NewExpectedDirectory(removed),
				},
			},
		})
	})

	if err != nil {
		t.Errorf("error = %v, want nil: refusing to delete a non-empty directory is not a failure", err)
	}
	if want := kept + ": left untouched (not empty)"; !strings.Contains(output, want) {
		t.Errorf("output does not report %q:\n%s", want, output)
	}
	if _, statErr := os.Stat(work); statErr != nil {
		t.Errorf("the contents of a non-empty directory were deleted: %v", statErr)
	}
	if _, statErr := os.Stat(removed); !os.IsNotExist(statErr) {
		t.Errorf("the empty directory should have been removed, stat error = %v", statErr)
	}
}

func TestBootstrapReset_FailsWhenAStepFailsAndStillReportsUntouched(t *testing.T) {
	notEmpty := fmt.Errorf("/home/example/src: %w (left untouched)", osagnostic.ErrDirectoryNotEmpty)
	var calls []string
	var err error
	output := captureOutput(func() {
		err = runBootstrapReset(t.Context(), []model.IMachineConfiguration{
			fakeStep{name: "src dir", uninstallErr: notEmpty, calls: &calls},
			fakeStep{name: "dotfiles", uninstallErr: errFakeStep, calls: &calls},
			fakeStep{name: "tools", calls: &calls},
		})
	})

	if want := []string{"tools.uninstall", "dotfiles.uninstall", "src dir.uninstall"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v, want %v (every step attempted, in reverse)", calls, want)
	}
	if err == nil {
		t.Fatal("error = nil, want a failure naming the failed step")
	}
	if !strings.Contains(err.Error(), "dotfiles") || strings.Contains(err.Error(), "src dir") {
		t.Errorf("error %q must list \"dotfiles\" and not the untouched directory", err)
	}
	if !strings.Contains(output, "src dir: left untouched (not empty)") {
		t.Errorf("output does not report the untouched directory:\n%s", output)
	}
}
