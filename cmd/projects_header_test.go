package cmd

import (
	"strings"
	"testing"
)

// The help used to say the default is "the same summary as status" (it
// lists every repo; status lists five) and that --all is "same as default"
// (it printed a differently worded totals line).
func TestProjectsHelpDescribesWhatTheCommandDoes(t *testing.T) {
	help := ProjectsCmd.Long + "\n" + ProjectsCmd.Flags().FlagUsages()

	for _, stale := range []string{"same as status", "same summary as", "same as default"} {
		if strings.Contains(help, stale) {
			t.Errorf("projects help still says %q", stale)
		}
	}
	for _, want := range []string{
		"lists every repository",
		"five most recently touched",
		"--limit",
		"detailed totals",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("projects help does not mention %q:\n%s", want, help)
		}
	}
}

func TestProjectsHeader(t *testing.T) {
	tests := []struct {
		total, dirty int
		want         string
	}{
		{4, 0, "Projects: 4 total"},
		{4, 2, "Projects: 4 total (2 dirty)"},
		{1, 1, "Projects: 1 total (1 dirty)"},
	}
	for _, tt := range tests {
		if got := projectsHeader(tt.total, tt.dirty); got != tt.want {
			t.Errorf("projectsHeader(%d, %d) = %q, want %q", tt.total, tt.dirty, got, tt.want)
		}
	}
}

// TestEveryProjectsListingLeadsWithTheSameHeader verifies the default
// view, the detailed (-v) view and --all agree on how the totals read.
func TestEveryProjectsListingLeadsWithTheSameHeader(t *testing.T) {
	repos := []RepoInfo{
		{Path: "/home/demo/src/one", Dirty: true, UncommittedFiles: 3, UntrackedFiles: 1, StatusOutput: "M a\nM b\nM c\n?? d\n"},
		{Path: "/home/demo/src/two"},
	}
	const header = "Projects: 2 total (1 dirty)"

	inline := formatProjectsInline(projectsOverview{Total: 2, Repos: repos}, 0)
	if !strings.HasPrefix(inline, header+"\n") {
		t.Errorf("default view starts %q, want %q", firstLine(inline), header)
	}
	if got := buildTotalsLine(2, repos, false); got != header {
		t.Errorf("detailed view totals = %q, want %q", got, header)
	}
	if got := buildSummaryLine(repos, projectsModeAll); !strings.HasPrefix(got, header) {
		t.Errorf("--all totals = %q, want them to start with %q", got, header)
	}
	if got := buildTotalsLine(2, repos, true); !strings.HasPrefix(got, "Projects: 2 total (1 dirty, ") {
		t.Errorf("verbose totals = %q", got)
	}
}

func TestRecentHeading(t *testing.T) {
	if got := recentHeading(12, 0); got != "Recently touched (12):" {
		t.Errorf("recentHeading(12, 0) = %q", got)
	}
	if got := recentHeading(5, 5); got != "Last 5 recently touched:" {
		t.Errorf("recentHeading(5, 5) = %q", got)
	}
}
