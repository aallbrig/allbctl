package cmd

import (
	"strings"
	"testing"
)

func TestQuantity(t *testing.T) {
	tests := []struct {
		count int
		noun  string
		want  string
	}{
		{0, "update", "0 updates"},
		{1, "update", "1 update"},
		{2, "update", "2 updates"},
		{1, ".db file", "1 .db file"},
		{3, "package manager", "3 package managers"},
	}
	for _, tt := range tests {
		if got := quantity(tt.count, tt.noun); got != tt.want {
			t.Errorf("quantity(%d, %q) = %q, want %q", tt.count, tt.noun, got, tt.want)
		}
	}
}

func TestPlural(t *testing.T) {
	if got := plural(1, "wants an update", "want updates"); got != "wants an update" {
		t.Errorf("plural(1) = %q", got)
	}
	if got := plural(0, "wants an update", "want updates"); got != "want updates" {
		t.Errorf("plural(0) = %q", got)
	}
}

// TestCountsOfOneAreSingular covers every place a count is printed with a
// noun: "(1 updates available)" was the reported one.
func TestCountsOfOneAreSingular(t *testing.T) {
	brew := packageManagerUpdate{Name: "brew", Description: "Update Homebrew"}
	oneFile := &DatabaseInfo{Name: "sqlite3", ClientVersion: "3.45.1", DatabaseFiles: []string{"/home/demo/src/app/app.db"}}
	oneBucket := awsRegionReport{Region: "eu-west-1", Counts: map[string]int64{"s3::bucket": 1}}
	oneDirty := []RepoInfo{{Dirty: true, StatusOutput: "Changes not staged for commit:\n\tmodified:   main.go\n"}}

	tests := []struct {
		name string
		got  string
		want string
	}{
		{"update plan", formatUpdatePlanLine(brew, 1), "(1 update available)"},
		{"update plan, several", formatUpdatePlanLine(brew, 2), "(2 updates available)"},
		{"package count", formatPackageCount("brew", 1, 0), "1 package"},
		{"model count", formatPackageCount("ollama", 1, 0), "1 model"},
		{"vm count", formatPackageCount("vagrant", 1, 0), "1 VM"},
		{"wanting updates", formatPackageCount("brew", 3, 1), "(1 wants an update)"},
		{"wanting updates, several", formatPackageCount("brew", 3, 2), "(2 want updates)"},
		{"database files", formatDatabaseSummary(oneFile), ", 1 .db file\n"},
		{"keyring", parseKeyctlShow(" 1 --alswrv 1000 1000 \\_ user: example-token\n"), "1 key in user keyring"},
		{"changed files", buildTotalsLine(1, oneDirty, true), "(1 dirty, 1 file)"},
		{"aws resources", formatAWSRegionReport(oneBucket), "(Total: 1 resource)"},
		{"failed managers", updateFailureMessage(1, 1), "1 of 1 package manager failed to update:"},
		{"failed managers, several attempted", updateFailureMessage(1, 3), "1 of 3 package managers failed to update:"},
		{"cpu layout", formatCPULayout(1, 4), "1 socket, 4 cores per socket"},
		{"cpu layout, several", formatCPULayout(2, 1), "2 sockets, 1 core per socket"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(tt.got, tt.want) {
				t.Errorf("got %q, want it to contain %q", tt.got, tt.want)
			}
			for _, wrong := range []string{" 1 packages", "1 models", "1 VMs", "1 updates", "1 files", "1 keys", "1 resources", "1 sockets"} {
				if strings.Contains(tt.got, wrong) {
					t.Errorf("got %q, which says %q", tt.got, strings.TrimSpace(wrong))
				}
			}
		})
	}
}
