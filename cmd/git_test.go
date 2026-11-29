package cmd

import (
	"testing"
)

func TestFormatGitConfigInfo(t *testing.T) {
	t.Run("everything configured", func(t *testing.T) {
		got := formatGitConfigInfo(&GitConfigInfo{
			UserName:   "Example Dev",
			UserEmail:  "dev@example.test",
			CoreEditor: "vim",
		})
		want := "Git Global Configuration:\n\n" +
			"  User Name:  Example Dev\n" +
			"  User Email: dev@example.test\n" +
			"  Editor:     vim\n"
		assertText(t, got, want)
	})

	t.Run("nothing configured", func(t *testing.T) {
		got := formatGitConfigInfo(&GitConfigInfo{})
		want := "Git Global Configuration:\n\n" +
			"  User Name:  (not set)\n" +
			"  User Email: (not set)\n" +
			"  Editor:     (not set)\n"
		assertText(t, got, want)
	})

	t.Run("partially configured", func(t *testing.T) {
		got := formatGitConfigInfo(&GitConfigInfo{UserName: "Example Dev"})
		want := "Git Global Configuration:\n\n" +
			"  User Name:  Example Dev\n" +
			"  User Email: (not set)\n" +
			"  Editor:     (not set)\n"
		assertText(t, got, want)
	})
}

// TestGitGlobalConfigMissingKey verifies an unset key reads as empty rather
// than as an error string.
func TestGitGlobalConfigMissingKey(t *testing.T) {
	if got := gitGlobalConfig(t.Context(), "allbctl.no-such-key"); got != "" {
		t.Errorf("gitGlobalConfig() = %q, want empty for an unset key", got)
	}
}
