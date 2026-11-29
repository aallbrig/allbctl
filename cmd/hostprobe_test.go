package cmd

import (
	"sync"
	"testing"
)

// requireHostProbes marks a test that inspects the machine it runs on: it
// runs the tools that happen to be installed, reads the user's
// configuration or uses the network, so how long it takes and what it finds
// depend on the host. Such a test is skipped by `go test -short` (`task
// test:short`, the pre-push gate) and runs in the full `task test`.
//
// A test of fixed sample input must not call this.
func requireHostProbes(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("probes the real host; skipped in -short mode")
	}
}

var (
	hostStatusOnce sync.Once
	hostStatusText string
)

// hostStatusOutput returns the text `allbctl status` prints on this host.
// The report takes seconds to gather, so the tests that only read it share
// one run.
func hostStatusOutput(t *testing.T) string {
	t.Helper()
	requireHostProbes(t)
	hostStatusOnce.Do(func() {
		hostStatusText = captureStatusStdout(t, func() { printSystemInfo(t.Context()) })
	})
	return hostStatusText
}
