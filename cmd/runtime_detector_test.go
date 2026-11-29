package cmd

import (
	"testing"
)

func TestDetectGamingPlatforms(t *testing.T) {
	checks := detectGamingPlatforms()

	// Test should always return a map (empty if no gaming platforms found)
	if checks == nil {
		t.Error("detectGamingPlatforms returned nil, expected a map")
	}
}

func TestDetectSteamCommand(t *testing.T) {
	cmd := detectSteamCommand()

	// This test is environment-dependent, so we just check the return type
	// If Steam is installed, cmd should be non-nil and have elements
	// If Steam is not installed, cmd should be nil
	if cmd != nil {
		if len(cmd) == 0 {
			t.Error("detectSteamCommand returned empty slice, expected nil or non-empty slice")
		}
	}
}
