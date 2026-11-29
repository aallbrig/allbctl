package cmd

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// Nothing in this file runs a package manager: every update goes through a
// fake executor.

var errFakeUpdate = errors.New("exit status 100")

func fakeRegistry() []packageManagerUpdate {
	return []packageManagerUpdate{
		{Name: "apt", NeedsSudo: true, Description: "apt things", Commands: [][]string{{"apt-get", "upgrade", "-y"}}},
		{Name: "brew", Description: "brew things", Commands: [][]string{{"brew", "upgrade"}}},
		{Name: "npm", Description: "npm things", Commands: [][]string{{"npm", "update", "-g"}}},
	}
}

// fakeUpdateRun returns an updateRun whose executor fails the managers named
// in failing and records every manager it was asked to update.
func fakeUpdateRun(executed *[]string, failing ...string) updateRun {
	registry := fakeRegistry()
	return updateRun{
		registry: registry,
		detected: updateManagerNames(registry),
		pending:  func(context.Context, string) int { return 0 },
		execute: func(_ context.Context, mgr packageManagerUpdate) error {
			*executed = append(*executed, mgr.Name)
			if slices.Contains(failing, mgr.Name) {
				return errFakeUpdate
			}
			return nil
		},
	}
}

func TestValidateRequestedManagers(t *testing.T) {
	registry := fakeRegistry()

	if err := validateRequestedManagers(registry, nil); err != nil {
		t.Errorf("no --managers must be valid, got %v", err)
	}
	if err := validateRequestedManagers(registry, []string{"npm", "apt"}); err != nil {
		t.Errorf("known managers must be valid, got %v", err)
	}

	err := validateRequestedManagers(registry, []string{"apt", "definitely-not-a-manager", "pip"})
	if err == nil {
		t.Fatal("an unknown manager must be rejected, not silently skipped")
	}
	if !isUsageError(err) {
		t.Errorf("error %v must be a usage error (exit code 2)", err)
	}
	for _, want := range []string{`"definitely-not-a-manager"`, `"pip"`, "apt, brew, npm"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestRunManagerUpdates_FinishesTheRemainingManagersAfterAFailure(t *testing.T) {
	var executed []string
	run := fakeUpdateRun(&executed, "brew")

	var results []updateResult
	captureOutput(func() {
		results = runManagerUpdates(t.Context(), run.registry, run.execute)
	})

	if want := []string{"apt", "brew", "npm"}; !slices.Equal(executed, want) {
		t.Errorf("executed = %v, want %v: a failure must not stop the remaining managers", executed, want)
	}
	wantOutcomes := []updateOutcome{updateSucceeded, updateFailed, updateSucceeded}
	for i, result := range results {
		if result.Outcome != wantOutcomes[i] {
			t.Errorf("%s outcome = %v, want %v", result.Manager, result.Outcome, wantOutcomes[i])
		}
	}
	if !errors.Is(results[1].Err, errFakeUpdate) {
		t.Errorf("the failed manager must carry its error, got %v", results[1].Err)
	}
}

func TestRunManagerUpdates_SkipsQueuedManagersOnceInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var executed []string
	execute := func(_ context.Context, mgr packageManagerUpdate) error {
		executed = append(executed, mgr.Name)
		cancel() // Ctrl-C arrives while the first manager is running.
		return context.Canceled
	}

	var results []updateResult
	captureOutput(func() {
		results = runManagerUpdates(ctx, fakeRegistry(), execute)
	})

	if want := []string{"apt"}; !slices.Equal(executed, want) {
		t.Errorf("executed = %v, want %v: nothing may start after an interrupt", executed, want)
	}
	summary := summarizeUpdate(results)
	if got := resultNames(summary.failed); !slices.Equal(got, []string{"apt"}) {
		t.Errorf("failed = %v, want the interrupted manager", got)
	}
	if got := resultNames(summary.skipped); !slices.Equal(got, []string{"brew", "npm"}) {
		t.Errorf("skipped = %v, want the managers that never started", got)
	}
}

func resultNames(results []updateResult) []string {
	names := make([]string, 0, len(results))
	for _, result := range results {
		names = append(names, result.Manager)
	}
	return names
}

func TestUpdateSummary_ExitDecision(t *testing.T) {
	ok := updateResult{Manager: "apt", Outcome: updateSucceeded}
	failed := updateResult{Manager: "brew", Outcome: updateFailed, Err: errFakeUpdate}
	skipped := updateResult{Manager: "npm", Outcome: updateSkipped, Reason: "not detected on this system"}

	testCases := []struct {
		name        string
		results     []updateResult
		interrupted bool
		wantCode    int
		wantInError []string
	}{
		{name: "nothing to do", wantCode: exitOK},
		{name: "everything succeeded", results: []updateResult{ok}, wantCode: exitOK},
		{name: "a skipped manager is not a failure", results: []updateResult{ok, skipped}, wantCode: exitOK},
		{
			name:        "one failure fails the run",
			results:     []updateResult{ok, failed, skipped},
			wantCode:    exitFailure,
			wantInError: []string{"1 of 2", "brew", errFakeUpdate.Error()},
		},
		{
			name:        "an interrupt wins over success",
			results:     []updateResult{ok},
			interrupted: true,
			wantCode:    exitInterrupted,
			wantInError: []string{"interrupted"},
		},
		{
			name:        "an interrupt wins over failure",
			results:     []updateResult{failed},
			interrupted: true,
			wantCode:    exitInterrupted,
			wantInError: []string{"interrupted"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := summarizeUpdate(tc.results).err(tc.interrupted)

			if got := exitCodeFor(err, false); got != tc.wantCode {
				t.Errorf("exit code = %d, want %d (error: %v)", got, tc.wantCode, err)
			}
			for _, want := range tc.wantInError {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("error %v does not mention %q", err, want)
				}
			}
			if err != nil && strings.Contains(err.Error(), "apt") {
				t.Errorf("error %q names a manager that succeeded", err)
			}
		})
	}
}

func TestUpdateSummary_Lines(t *testing.T) {
	summary := summarizeUpdate([]updateResult{
		{Manager: "apt", Outcome: updateSucceeded},
		{Manager: "brew", Outcome: updateFailed, Err: errFakeUpdate},
		{Manager: "npm", Outcome: updateSkipped, Reason: "interrupted"},
		{Manager: "gem", Outcome: updateSucceeded},
	})

	want := []string{
		"Updated successfully: apt, gem",
		"Failed: brew",
		"Skipped: npm (interrupted)",
	}
	if got := summary.lines(); !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}

	if got := summarizeUpdate(nil).lines(); len(got) != 0 {
		t.Errorf("an empty run has no summary lines, got %q", got)
	}
}

func TestUpdateRun_ReportsFailureAfterUpdatingEverything(t *testing.T) {
	var executed []string
	run := fakeUpdateRun(&executed, "apt")

	var err error
	output := captureOutput(func() { err = run.run(t.Context()) })

	if want := []string{"apt", "brew", "npm"}; !slices.Equal(executed, want) {
		t.Errorf("executed = %v, want %v", executed, want)
	}
	if got := exitCodeFor(err, false); got != exitFailure {
		t.Errorf("exit code = %d, want %d: a failed manager must fail the command (error: %v)", got, exitFailure, err)
	}
	for _, want := range []string{"Updated successfully: brew, npm", "Failed: apt"} {
		if !strings.Contains(output, want) {
			t.Errorf("summary is missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, errFakeUpdate.Error()) {
		t.Errorf("the error detail belongs on stderr (reported once, by the root command), not stdout:\n%s", output)
	}
}

func TestUpdateRun_DryRunExecutesNothingAndSucceeds(t *testing.T) {
	var executed []string
	run := fakeUpdateRun(&executed, "apt", "brew", "npm")
	run.dryRun = true

	var err error
	output := captureOutput(func() { err = run.run(t.Context()) })

	if err != nil {
		t.Errorf("error = %v, want nil: --dry-run never fails because an update would", err)
	}
	if len(executed) != 0 {
		t.Errorf("--dry-run executed %v", executed)
	}
	if !strings.Contains(output, "sudo apt-get upgrade -y") {
		t.Errorf("dry run does not show the commands it would run:\n%s", output)
	}
}

func TestUpdateRun_RequestedButNotDetectedIsSkippedNotFailed(t *testing.T) {
	var executed []string
	run := fakeUpdateRun(&executed)
	run.detected = []string{"npm"}
	run.requested = []string{"apt", "npm"}

	var err error
	output := captureOutput(func() { err = run.run(t.Context()) })

	if err != nil {
		t.Errorf("error = %v, want nil", err)
	}
	if want := []string{"npm"}; !slices.Equal(executed, want) {
		t.Errorf("executed = %v, want %v", executed, want)
	}
	for _, want := range []string{"Updated successfully: npm", "Skipped: apt (not detected on this system)"} {
		if !strings.Contains(output, want) {
			t.Errorf("summary is missing %q:\n%s", want, output)
		}
	}
}

func TestUpdateRun_InterruptIsReportedAsInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	registry := fakeRegistry()
	run := updateRun{
		registry: registry,
		detected: updateManagerNames(registry),
		pending:  func(context.Context, string) int { return 0 },
		execute: func(context.Context, packageManagerUpdate) error {
			cancel()
			return context.Canceled
		},
	}

	var err error
	output := captureOutput(func() { err = run.run(ctx) })

	if !errors.Is(err, errInterrupted) {
		t.Errorf("error = %v, want errInterrupted so the exit code is %d", err, exitInterrupted)
	}
	if !strings.Contains(output, "Skipped: brew (interrupted), npm (interrupted)") {
		t.Errorf("summary does not list the managers that never started:\n%s", output)
	}
}

func TestUpdateRun_NothingDetected(t *testing.T) {
	var executed []string
	run := fakeUpdateRun(&executed)
	run.detected = nil

	var err error
	output := captureOutput(func() { err = run.run(t.Context()) })

	if err != nil {
		t.Errorf("error = %v, want nil", err)
	}
	if !strings.Contains(output, "No updatable package managers detected on this system.") {
		t.Errorf("output = %q", output)
	}
}
