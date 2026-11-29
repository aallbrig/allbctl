package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/proc"
)

// fakeSecurityTools answers the key-inventory tools from fixed samples and
// records every command line it was asked to run.
type fakeSecurityTools struct {
	mu      sync.Mutex
	ran     []string
	outputs map[string]string
	// hang names the tools that never answer on their own.
	hang map[string]bool
	// fail names the tools that exit non-zero after printing their output.
	fail map[string]bool
}

func (f *fakeSecurityTools) run(ctx context.Context, name string, args ...string) (string, error) {
	f.mu.Lock()
	f.ran = append(f.ran, strings.Join(append([]string{name}, args...), " "))
	f.mu.Unlock()

	if f.hang[name] {
		<-ctx.Done()
		return "", fmt.Errorf("%s: %w", name, proc.ErrTimeout)
	}
	if f.fail[name] {
		return f.outputs[name], fmt.Errorf("%s: exit status 1", name)
	}
	return f.outputs[name], nil
}

func (f *fakeSecurityTools) commandFor(tool string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, line := range f.ran {
		if strings.HasPrefix(line, tool+" ") {
			return line
		}
	}
	return ""
}

func fakeSecurityHost(goos string, tools *fakeSecurityTools) securityHost {
	return securityHost{
		goos:                goos,
		installed:           func(string) bool { return true },
		run:                 tools.run,
		sshAgentReachable:   func() bool { return true },
		gnupgKeyringPresent: func() bool { return true },
		timeout:             time.Minute,
	}
}

func TestSecurityHostGathersEveryTool(t *testing.T) {
	tools := &fakeSecurityTools{outputs: map[string]string{
		sshAddBinary: sampleSSHAddList,
		gpgBinary:    sampleGPGListKeys,
		"keyctl":     sampleKeyctlShow,
	}}

	info := fakeSecurityHost(goosLinux, tools).gather(t.Context())

	if len(info.SSHKeys) != 2 || len(info.GPGKeys) != 2 || info.KeyringKeys != 3 {
		t.Errorf("gather() = %d ssh, %d gpg, %d keyring keys; want 2, 2, 3",
			len(info.SSHKeys), len(info.GPGKeys), info.KeyringKeys)
	}
	if info.SSHNotice != "" || info.GPGNotice != "" || info.KeyringNotice != "" {
		t.Errorf("gather() left notices %q %q %q, want none", info.SSHNotice, info.GPGNotice, info.KeyringNotice)
	}
	assertStrings(t, []string{info.SSHStatus, info.GPGStatus, info.KeyringStatus},
		[]string{output.ProbeOK, output.ProbeOK, output.ProbeOK})
}

// A tool that ran and failed has not said "there are no keys"; neither the
// text nor the status may claim it did.
func TestFailedSecurityToolIsReportedAsUnknown(t *testing.T) {
	tools := &fakeSecurityTools{
		outputs: map[string]string{sshAddBinary: sampleSSHAddList},
		fail:    map[string]bool{gpgBinary: true},
	}

	info := fakeSecurityHost(goosDarwin, tools).gather(t.Context())

	if info.GPGStatus != output.ProbeError || info.SSHStatus != output.ProbeOK {
		t.Errorf("statuses = ssh %q, gpg %q; want ok, error", info.SSHStatus, info.GPGStatus)
	}
	text := formatSecurityInfo(info, false)
	if !strings.Contains(text, "  GPG Keys:\n    gpg: failed, so its answer is unknown\n") || strings.Contains(text, "No GPG keys found") {
		t.Errorf("formatSecurityInfo() does not report the failure:\n%s", text)
	}
}

// `ssh-add -l` exits 1 when the agent answers with an empty list; that is
// an answer, not a failure.
func TestSSHAgentWithNoIdentitiesIsAnAnswer(t *testing.T) {
	tools := &fakeSecurityTools{
		outputs: map[string]string{sshAddBinary: "The agent has no identities."},
		fail:    map[string]bool{sshAddBinary: true},
	}

	info := fakeSecurityHost(goosDarwin, tools).gather(t.Context())

	if info.SSHStatus != output.ProbeOK || info.SSHNotice != "" || len(info.SSHKeys) != 0 {
		t.Errorf("ssh = status %q, notice %q, keys %v; want ok, no notice, no keys", info.SSHStatus, info.SSHNotice, info.SSHKeys)
	}
	if text := formatSecurityInfo(info, false); !strings.Contains(text, "    No keys loaded\n") {
		t.Errorf("formatSecurityInfo() = %q, want \"No keys loaded\"", text)
	}
}

// TestGPGProbeCannotStartDaemons pins the flags that keep gpg from
// launching gpg-agent/keyboxd, prompting, or rewriting the trust database.
func TestGPGProbeCannotStartDaemons(t *testing.T) {
	tools := &fakeSecurityTools{}
	fakeSecurityHost(goosDarwin, tools).gather(t.Context())

	command := tools.commandFor(gpgBinary)
	for _, flag := range []string{"--no-autostart", "--batch", "--no-tty", "--no-auto-check-trustdb", "--list-keys"} {
		if !slices.Contains(strings.Fields(command), flag) {
			t.Errorf("gpg was run as %q, want %s in it", command, flag)
		}
	}
}

func TestSecurityProbesAreSkippedWithoutTheirPrerequisite(t *testing.T) {
	tools := &fakeSecurityTools{outputs: map[string]string{
		sshAddBinary: sampleSSHAddList,
		gpgBinary:    sampleGPGListKeys,
	}}
	host := fakeSecurityHost(goosDarwin, tools)
	host.sshAgentReachable = func() bool { return false }
	host.gnupgKeyringPresent = func() bool { return false }

	info := host.gather(t.Context())

	if len(tools.ran) != 0 {
		t.Errorf("gather() ran %v, want nothing without an agent socket or a keyring", tools.ran)
	}
	if len(info.SSHKeys) != 0 || len(info.GPGKeys) != 0 {
		t.Errorf("gather() = %v, %v; want no keys", info.SSHKeys, info.GPGKeys)
	}
	if info.SSHStatus != output.ProbeNotConfigured || info.GPGStatus != output.ProbeNotConfigured {
		t.Errorf("statuses = %q, %q; want notConfigured", info.SSHStatus, info.GPGStatus)
	}
	if info.KeyringStatus != output.ProbeUnsupported {
		t.Errorf("KeyringStatus = %q on macOS, want unsupported", info.KeyringStatus)
	}
}

func TestKeyctlIsOnlyAskedOnLinux(t *testing.T) {
	tools := &fakeSecurityTools{}
	fakeSecurityHost(goosDarwin, tools).gather(t.Context())
	if command := tools.commandFor("keyctl"); command != "" {
		t.Errorf("gather() on macOS ran %q", command)
	}
}

// TestStuckSecurityToolIsReportedNotWaitedFor is the regression test for
// `status security` taking as long as the general command deadline: a tool
// that hangs is stopped at the per-probe timeout, the others still answer,
// and the section says what happened instead of "no keys".
func TestStuckSecurityToolIsReportedNotWaitedFor(t *testing.T) {
	tools := &fakeSecurityTools{
		outputs: map[string]string{sshAddBinary: sampleSSHAddList},
		hang:    map[string]bool{gpgBinary: true},
	}
	host := fakeSecurityHost(goosDarwin, tools)
	host.timeout = 20 * time.Millisecond

	start := time.Now()
	info := host.gather(t.Context())
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("gather() took %s with one stuck tool", elapsed)
	}

	if len(info.SSHKeys) != 2 {
		t.Errorf("SSHKeys = %v, want the 2 sample keys despite gpg hanging", info.SSHKeys)
	}
	if want := "gpg: timed out after 20ms"; info.GPGNotice != want {
		t.Errorf("GPGNotice = %q, want %q", info.GPGNotice, want)
	}
	if info.GPGStatus != output.ProbeTimedOut {
		t.Errorf("GPGStatus = %q, want %q", info.GPGStatus, output.ProbeTimedOut)
	}
	text := formatSecurityInfo(info, false)
	if !strings.Contains(text, "  GPG Keys:\n    gpg: timed out after 20ms\n") || strings.Contains(text, "No GPG keys found") {
		t.Errorf("formatSecurityInfo() does not report the timeout:\n%s", text)
	}
}

// TestSecurityToolsRunConcurrently fails when the probes are serialized:
// each fake only returns once all of them have started.
func TestSecurityToolsRunConcurrently(t *testing.T) {
	const probes = 3
	started := make(chan struct{}, probes)
	release := make(chan struct{})
	var once sync.Once

	host := fakeSecurityHost(goosLinux, &fakeSecurityTools{})
	host.run = func(ctx context.Context, name string, _ ...string) (string, error) {
		started <- struct{}{}
		if len(started) == probes {
			once.Do(func() { close(release) })
		}
		select {
		case <-release:
			return "", nil
		case <-ctx.Done():
			return "", fmt.Errorf("%s: %w", name, proc.ErrTimeout)
		}
	}
	host.timeout = 10 * time.Second

	info := host.gather(t.Context())
	if info.SSHNotice != "" || info.GPGNotice != "" || info.KeyringNotice != "" {
		t.Errorf("probes waited for each other: %q %q %q", info.SSHNotice, info.GPGNotice, info.KeyringNotice)
	}
}

func TestSSHAgentReachable(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "agent.sock")
	if err := os.WriteFile(socket, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		goos string
		env  map[string]string
		want bool
	}{
		{"no socket variable", goosDarwin, nil, false},
		{"socket variable names a missing path", goosLinux, map[string]string{"SSH_AUTH_SOCK": socket + ".gone"}, false},
		{"socket exists", goosLinux, map[string]string{"SSH_AUTH_SOCK": socket}, true},
		{"windows uses a named pipe", goosWindows, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sshAgentReachable(tt.goos, fakeEnv(tt.env)); got != tt.want {
				t.Errorf("sshAgentReachable() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAnyEntryExists(t *testing.T) {
	withKeyring, empty := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(withKeyring, "pubring.kbx"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if !anyEntryExists([]string{empty, withKeyring}, gnupgKeyrings) {
		t.Error("anyEntryExists() = false for a home with pubring.kbx")
	}
	if anyEntryExists([]string{empty}, gnupgKeyrings) {
		t.Error("anyEntryExists() = true for a home without a keyring")
	}
}
