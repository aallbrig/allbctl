package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestMain keeps the tests of this package away from the developer's keys.
//
// Several tests run the real commands against the machine they run on (see
// requireHostProbes). `status security` asks gpg and ssh-add, and gpg can
// start gpg-agent, keyboxd or dirmngr, which then outlive the test run. So
// for the whole test binary GNUPGHOME names a directory that does not
// exist — without a keyring gpg is never run — and there is no SSH agent
// socket. The paths on which those tools are asked are tested with fakes
// (securityHost) and, end to end, with fake binaries in test/acceptance.
func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "allbctl-cmd-test-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "creating a temporary directory: %v\n", err)
		return 1
	}
	defer func() {
		if removeErr := os.RemoveAll(dir); removeErr != nil {
			fmt.Fprintf(os.Stderr, "leaving %s behind: %v\n", dir, removeErr)
		}
	}()

	if err := os.Setenv("GNUPGHOME", filepath.Join(dir, "no-gnupg-home")); err != nil {
		fmt.Fprintf(os.Stderr, "pinning GNUPGHOME: %v\n", err)
		return 1
	}
	// Nothing a test caches may land in the developer's own cache directory.
	if err := os.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache")); err != nil {
		fmt.Fprintf(os.Stderr, "pinning XDG_CACHE_HOME: %v\n", err)
		return 1
	}
	if err := os.Unsetenv("SSH_AUTH_SOCK"); err != nil {
		fmt.Fprintf(os.Stderr, "clearing SSH_AUTH_SOCK: %v\n", err)
		return 1
	}
	// No test may contact the public-address service or the connectivity
	// probe's target: the tests of those set up local stand-ins (see
	// newPublicIPStub and localConnectivityProbe).
	publicIPService = ""
	connectivityProbeAddress = "127.0.0.1:0"
	return m.Run()
}

// TestRealKeyToolsAreOutOfReach fails if a test of this package could make
// allbctl run the real gpg, or ask the developer's SSH agent.
func TestRealKeyToolsAreOutOfReach(t *testing.T) {
	host := localSecurityHost()

	if host.gnupgKeyringPresent() {
		t.Errorf("a GnuPG keyring is visible to the tests (GNUPGHOME=%q): gpg would be run for real", os.Getenv("GNUPGHOME"))
	}
	// On Windows the agent is a fixed named pipe, not something the
	// environment can hide; ssh-add only asks it and starts nothing.
	if hostGOOS != goosWindows && host.sshAgentReachable() {
		t.Errorf("an SSH agent is visible to the tests (SSH_AUTH_SOCK=%q)", os.Getenv("SSH_AUTH_SOCK"))
	}

	for _, probe := range host.probes() {
		if probe.tool == gpgBinary && probe.ready {
			t.Error("the gpg probe is ready to run")
		}
	}
}
