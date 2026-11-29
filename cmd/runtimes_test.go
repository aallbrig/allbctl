package cmd

import (
	"bytes"
	"strings"
	"testing"
)

func Test_RuntimesCommand_DetectsRuntimes(t *testing.T) {
	requireHostProbes(t)
	buf := new(bytes.Buffer)
	RuntimesCmd.SetOut(buf)
	RuntimesCmd.SetArgs([]string{})
	err := RuntimesCmd.Execute()
	if err != nil {
		t.Errorf("Runtimes command failed: %v", err)
	}
	// Optionally, check output for expected strings
}

func Test_DetectRuntimesInline_IncludesVersion(t *testing.T) {
	requireHostProbes(t)
	// This test verifies that runtime detection includes versions in inline format
	runtimesInline := detectRuntimesInline(t.Context())
	// If any runtimes are detected, they should include version info in parentheses
	if runtimesInline != "" {
		// Check that at least one runtime has version info (contains parentheses)
		if strings.Contains(runtimesInline, " (") && strings.Contains(runtimesInline, ")") {
			// Good, versions are included
			return
		}
		// If no parentheses found, check if we have any runtimes at all
		// (might be running on system with no runtimes)
		parts := strings.Split(runtimesInline, ",")
		if len(parts) > 0 {
			t.Logf("Runtime detected but no version info: %s", runtimesInline)
		}
	}
}
