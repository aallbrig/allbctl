package cmd

import (
	"testing"
)

const sampleListUnits = `  cron.service            loaded active running Regular background program processing daemon
  dbus.service            loaded active running D-Bus System Message Bus
  ssh.service             loaded active running OpenBSD Secure Shell server
`

// Failed units are prefixed with a bullet.
const sampleFailedUnits = `● example-backup.service loaded failed failed Example nightly backup
`

func TestCountUnitLines(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   int
	}{
		{"no units", "", 0},
		{"blank output", "\n", 0},
		{"running units", sampleListUnits, 3},
		{"one failed unit", sampleFailedUnits, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := countUnitLines(tt.output); got != tt.want {
				t.Errorf("countUnitLines() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestListUnitsArgs(t *testing.T) {
	assertStrings(t, listUnitsArgs(false, unitStateRunning),
		[]string{"list-units", "--type=service", "--state=running", "--no-pager", "--no-legend"})
	assertStrings(t, listUnitsArgs(true, unitStateFailed),
		[]string{"--user", "list-units", "--type=service", "--state=failed", "--no-pager", "--no-legend"})
}

func TestFormatSystemctlInfo(t *testing.T) {
	t.Run("healthy", func(t *testing.T) {
		got := formatSystemctlInfo(&SystemctlInfo{SystemRunning: 42, UserRunning: 7})
		want := "Systemd Services:\n\n" +
			"  System Services:\n    Running: 42\n\n" +
			"  User Services:\n    Running: 7\n"
		assertText(t, got, want)
	})

	t.Run("failures are called out", func(t *testing.T) {
		got := formatSystemctlInfo(&SystemctlInfo{SystemRunning: 40, SystemFailed: 2, UserRunning: 7, UserFailed: 1})
		want := "Systemd Services:\n\n" +
			"  System Services:\n    Running: 40 (2 failed)\n\n" +
			"  User Services:\n    Running: 7 (1 failed)\n"
		assertText(t, got, want)
	})
}
