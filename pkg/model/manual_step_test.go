package model_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/aallbrig/allbctl/pkg/model"
)

var errExitStatus = errors.New("exit status 100")

func TestManualStepError(t *testing.T) {
	err := model.NewManualStep("run: sudo apt install -y gh")

	if got, want := err.Error(), "manual step required: run: sudo apt install -y gh"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}

	instruction, ok := model.ManualInstruction(fmt.Errorf("wrapped: %w", err))
	if !ok || instruction != "run: sudo apt install -y gh" {
		t.Errorf("ManualInstruction(wrapped) = %q, %v; want the instruction back", instruction, ok)
	}
	if model.IsManualStep(errExitStatus) {
		t.Error("IsManualStep() = true for an ordinary failure")
	}
	if model.IsManualStep(nil) {
		t.Error("IsManualStep(nil) = true")
	}
}

// TestManualStepSurvivesGroupFlattening verifies a member's manual step is
// still recognisable in the per-step failures a group reports.
func TestManualStepSurvivesGroupFlattening(t *testing.T) {
	group := model.MachineConfigurationGroup{
		GroupName: "Required Tools",
		Configs: []model.IMachineConfiguration{
			fakeConfig{name: "needs-root", validateErr: errBoom, installErr: model.NewManualStep("run: sudo apt install -y gh")},
			fakeConfig{name: "broken", validateErr: errBoom, installErr: errExitStatus},
		},
	}
	_, err := group.Install(t.Context())

	failures := model.Failures("Required Tools", err)
	if len(failures) != 2 {
		t.Fatalf("Failures() = %v, want 2 entries", failures)
	}
	if !model.IsManualStep(failures[0].Err) {
		t.Errorf("failures[0] = %+v, want the manual step", failures[0])
	}
	if model.IsManualStep(failures[1].Err) {
		t.Errorf("failures[1] = %+v must stay an ordinary failure", failures[1])
	}
}
