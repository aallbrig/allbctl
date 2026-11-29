package cmd

import (
	"io"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// captureOutput redirects os.Stdout to a pipe, runs fn, and returns what was printed.
func captureOutput(fn func()) string {
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		panic("captureOutput: failed to create pipe: " + err.Error())
	}

	// Drain concurrently so fn cannot block on a full pipe buffer.
	captured := make(chan string, 1)
	go func() {
		var sb strings.Builder
		if _, err := io.Copy(&sb, r); err != nil {
			panic("captureOutput: failed to read pipe: " + err.Error())
		}
		captured <- sb.String()
	}()

	os.Stdout = w
	func() {
		defer func() { os.Stdout = old }()
		fn()
	}()
	if err := w.Close(); err != nil {
		panic("captureOutput: failed to close pipe: " + err.Error())
	}
	return <-captured
}

// ---------------------------------------------------------------------------
// Command registration smoke tests
// ---------------------------------------------------------------------------

// TestAllStatusSubcommandsRegistered verifies every status subcommand is wired up.
func TestAllStatusSubcommandsRegistered(t *testing.T) {
	expected := []string{
		"runtimes",
		"list-packages",
		"projects",
		"db",
		"network",
		"containers",
		"security",
		"systemctl",
		"git",
		"ports",
		"cloud-native",
	}

	registered := map[string]bool{}
	for _, c := range StatusCmd.Commands() {
		registered[c.Name()] = true
	}

	for _, name := range expected {
		if !registered[name] {
			t.Errorf("status subcommand %q is not registered", name)
		}
	}
}

// ---------------------------------------------------------------------------
// containers
// ---------------------------------------------------------------------------

// TestPrintContainersInfo verifies the function produces output without panicking.
func TestPrintContainersInfo(t *testing.T) {
	output := captureOutput(func() { PrintContainersInfo(t.Context()) })
	if !strings.Contains(output, "Containers") {
		t.Errorf("PrintContainersInfo() output missing 'Containers'\noutput:\n%s", output)
	}
}

// TestContainersCmdRegistered verifies ContainersCmd is a valid cobra command.
func TestContainersCmdRegistered(t *testing.T) {
	if ContainersCmd.Use == "" {
		t.Error("ContainersCmd.Use is empty")
	}
	if ContainersCmd.Short == "" {
		t.Error("ContainersCmd.Short is empty")
	}
}

// ---------------------------------------------------------------------------
// db
// ---------------------------------------------------------------------------

// TestPrintDatabaseSummaryForStatus verifies the function doesn't panic.
func TestPrintDatabaseSummaryForStatus(t *testing.T) {
	output := captureOutput(func() { PrintDatabaseSummaryForStatus(t.Context()) })
	// May print nothing if no databases found — just verify no panic.
	t.Logf("PrintDatabaseSummaryForStatus() output length: %d", len(output))
}

// TestDbCmdFlags verifies --detail / -d flags exist.
func TestDbCmdFlags(t *testing.T) {
	flag := DbCmd.Flags().Lookup("detail")
	if flag == nil {
		t.Error("--detail flag not found on DbCmd")
	}
	flagD := DbCmd.Flags().ShorthandLookup("d")
	if flagD == nil {
		t.Error("-d shorthand not found on DbCmd")
	}
}

// TestDbCmdRegistered verifies DbCmd is a valid cobra command.
func TestDbCmdRegistered(t *testing.T) {
	if DbCmd.Use == "" {
		t.Error("DbCmd.Use is empty")
	}
}

// ---------------------------------------------------------------------------
// ports
// ---------------------------------------------------------------------------

// TestPrintPortsInfo verifies the function produces output without panicking.
func TestPrintPortsInfo(t *testing.T) {
	output := captureOutput(func() { PrintPortsInfo(t.Context()) })
	if !strings.Contains(output, "Ports") {
		t.Errorf("PrintPortsInfo() output missing 'Ports'\noutput:\n%s", output)
	}
}

// TestGatherPortsInfo verifies gatherListeningPorts returns a non-nil struct.
func TestGatherPortsInfo(t *testing.T) {
	info := gatherListeningPorts(t.Context())
	if info == nil {
		t.Fatal("gatherListeningPorts() returned nil")
	}
	if info.TCPPorts < 0 {
		t.Errorf("gatherListeningPorts().TCPPorts = %d, want >= 0", info.TCPPorts)
	}
	if info.UDPPorts < 0 {
		t.Errorf("gatherListeningPorts().UDPPorts = %d, want >= 0", info.UDPPorts)
	}
	t.Logf("gatherListeningPorts(): TCP=%d UDP=%d total=%d", info.TCPPorts, info.UDPPorts, len(info.Ports))
}

// ---------------------------------------------------------------------------
// systemctl
// ---------------------------------------------------------------------------

// TestPrintSystemctlInfo verifies the function handles non-Linux gracefully.
func TestPrintSystemctlInfo(t *testing.T) {
	output := captureOutput(func() { PrintSystemctlInfo(t.Context()) })
	if runtime.GOOS != "linux" {
		if !strings.Contains(output, "only available on Linux") {
			t.Errorf("PrintSystemctlInfo() on non-Linux should say 'only available on Linux'\noutput:\n%s", output)
		}
	} else {
		// On Linux: either shows services or "not found" — just must not be empty.
		if output == "" {
			t.Error("PrintSystemctlInfo() produced no output on Linux")
		}
	}
	t.Logf("PrintSystemctlInfo() output length: %d", len(output))
}

// TestGatherSystemctlInfo verifies gatherSystemctlInfo never returns nil.
func TestGatherSystemctlInfo(t *testing.T) {
	info := gatherSystemctlInfo(t.Context())
	if info == nil {
		t.Fatal("gatherSystemctlInfo() returned nil")
	}
	if info.SystemRunning < 0 {
		t.Errorf("gatherSystemctlInfo().SystemRunning = %d, want >= 0", info.SystemRunning)
	}
	t.Logf("gatherSystemctlInfo(): sysRunning=%d sysFailed=%d userRunning=%d userFailed=%d",
		info.SystemRunning, info.SystemFailed, info.UserRunning, info.UserFailed)
}

// ---------------------------------------------------------------------------
// git config
// ---------------------------------------------------------------------------

// TestPrintGitConfigInfo verifies the function produces output without panicking.
func TestPrintGitConfigInfo(t *testing.T) {
	output := captureOutput(func() { PrintGitConfigInfo(t.Context()) })
	// Either shows git config or "Git is not installed" — must produce something.
	if output == "" {
		t.Error("PrintGitConfigInfo() produced no output")
	}
	t.Logf("PrintGitConfigInfo() output length: %d", len(output))
}

// TestGatherGitConfigInfo verifies gatherGitConfigInfo never returns nil.
func TestGatherGitConfigInfo(t *testing.T) {
	info := gatherGitConfigInfo(t.Context())
	if info == nil {
		t.Fatal("gatherGitConfigInfo() returned nil")
	}
	// Fields may be empty strings if not configured — that's fine.
	t.Logf("gatherGitConfigInfo(): name=%q email=%q editor=%q",
		info.UserName, info.UserEmail, info.CoreEditor)
}

// ---------------------------------------------------------------------------
// security
// ---------------------------------------------------------------------------

// TestPrintSecurityInfo verifies the function produces output without panicking.
func TestPrintSecurityInfo(t *testing.T) {
	output := captureOutput(func() { PrintSecurityInfo(t.Context()) })
	if !strings.Contains(output, "SSH Keys") {
		t.Errorf("PrintSecurityInfo() output missing 'SSH Keys'\noutput:\n%s", output)
	}
}

// TestGatherSecurityInfo verifies gatherSecurityInfo returns an initialized struct.
func TestGatherSecurityInfo(t *testing.T) {
	info := gatherSecurityInfo(t.Context())
	if info == nil {
		t.Fatal("gatherSecurityInfo() returned nil")
	}
	// Slices may be empty if no keys are loaded — that's valid.
	if info.SSHKeys == nil {
		t.Error("gatherSecurityInfo().SSHKeys is nil, expected initialized slice")
	}
	if info.GPGKeys == nil {
		t.Error("gatherSecurityInfo().GPGKeys is nil, expected initialized slice")
	}
	t.Logf("gatherSecurityInfo(): sshKeys=%d gpgKeys=%d keyring=%q",
		len(info.SSHKeys), len(info.GPGKeys), info.KeyringInfo)
}

// ---------------------------------------------------------------------------
// shared assertions
// ---------------------------------------------------------------------------

// assertStrings fails the test when got and want differ in length or content.
func assertStrings(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// assertText fails the test when two rendered blocks of output differ.
func assertText(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("output mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}
