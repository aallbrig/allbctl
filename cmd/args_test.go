package cmd

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestEveryCommandValidatesItsArguments guards against a new command that
// silently ignores stray arguments, which is cobra's default.
func TestEveryCommandValidatesItsArguments(t *testing.T) {
	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		if cmd.Args == nil {
			t.Errorf("%q has no Args validator: extra arguments would be silently ignored", cmd.CommandPath())
		}
		for _, sub := range cmd.Commands() {
			walk(sub)
		}
	}
	// Including the `help` and `completion` commands cobra adds.
	prepareBuiltinCommands(rootCmd)
	walk(rootCmd)
}

func TestValidateProjectsFlags(t *testing.T) {
	testCases := []struct {
		name              string
		all, dirty, clean bool
		limit             int
		wantErr           string
	}{
		{name: "defaults"},
		{name: "one selector", dirty: true, limit: 3},
		{name: "dirty and clean", dirty: true, clean: true, wantErr: "--clean and --dirty cannot be used together"},
		{name: "all and dirty", all: true, dirty: true, wantErr: "--all and --dirty cannot be used together"},
		{name: "negative limit", limit: -1, wantErr: "invalid --limit -1"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateProjectsFlags(tc.all, tc.dirty, tc.clean, tc.limit)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("error = %v, want nil", err)
				}
				return
			}
			if !isUsageError(err) || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %v, want a usage error containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestLimitRepos(t *testing.T) {
	repos := []RepoInfo{{Path: "a"}, {Path: "b"}, {Path: "c"}}
	for limit, want := range map[int]int{0: 3, 2: 2, 3: 3, 10: 3} {
		if got := len(limitRepos(repos, limit)); got != want {
			t.Errorf("limitRepos(limit=%d) kept %d repos, want %d", limit, got, want)
		}
	}
}

func TestUnknownNamesAreUsageErrors(t *testing.T) {
	if err := showDatabaseInfo(t.Context(), "definitely-not-a-database", false); !isUsageError(err) {
		t.Errorf("status db <unknown> = %v, want a usage error", err)
	}
	if err := listPackagesForManager(t.Context(), "definitely-not-a-manager"); !isUsageError(err) {
		t.Errorf("status list-packages <unknown> = %v, want a usage error", err)
	}
}
