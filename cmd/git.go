package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/aallbrig/allbctl/pkg/outputschema"
	"github.com/aallbrig/allbctl/pkg/proc"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// gitNotSet is shown for a global setting that has no value.
const gitNotSet = "(not set)"

// GitConfigCmd prints the identity and editor from the global git config.
var GitConfigCmd = &cobra.Command{
	Use:   "git",
	Short: "Display git global configuration",
	Long:  `Display git global configuration including user name, email, and editor.`,
	Args:  noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := commandContext(cmd)
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.git")
		defer span.End()
		if jsonRequested() {
			data := gatherGitData(ctx)
			return emitJSON(cmd, outputschema.KindStatusGit, &data)
		}
		PrintGitConfigInfo(ctx)
		return nil
	},
}

// GitConfigInfo holds the global git settings `status git` reports. A
// field is empty when the setting is not configured.
type GitConfigInfo struct {
	UserName   string
	UserEmail  string
	CoreEditor string
}

// PrintGitConfigInfo prints the global git identity and editor, or a
// one-line notice when git is not installed.
func PrintGitConfigInfo(ctx context.Context) {
	if !proc.Exists(gitBinary) {
		fmt.Println(notInstalledNotice(gitBinary))
		telemetry.Logger.InfoContext(ctx, "status.git", "installed", false)
		return
	}

	info := gatherGitConfigInfo(ctx)
	fmt.Print(formatGitConfigInfo(info))

	// Only whether each value is set is recorded, never the value itself.
	telemetry.Logger.InfoContext(ctx, "status.git",
		"installed", true,
		"user_name_set", info.UserName != "",
		"user_email_set", info.UserEmail != "",
		"editor_set", info.CoreEditor != "",
	)
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.Bool("git.user_name_set", info.UserName != ""),
		attribute.Bool("git.user_email_set", info.UserEmail != ""),
		attribute.Bool("git.editor_set", info.CoreEditor != ""),
	)
}

// formatGitConfigInfo renders the `status git` output.
func formatGitConfigInfo(info *GitConfigInfo) string {
	var b strings.Builder
	b.WriteString("Git Global Configuration:\n\n")
	fmt.Fprintf(&b, "  User Name:  %s\n", valueOrNotSet(info.UserName))
	fmt.Fprintf(&b, "  User Email: %s\n", valueOrNotSet(info.UserEmail))
	fmt.Fprintf(&b, "  Editor:     %s\n", valueOrNotSet(info.CoreEditor))
	return b.String()
}

func valueOrNotSet(value string) string {
	if value == "" {
		return gitNotSet
	}
	return value
}

// gatherGitConfigInfo reads the global git settings.
func gatherGitConfigInfo(ctx context.Context) *GitConfigInfo {
	return &GitConfigInfo{
		UserName:   gitGlobalConfig(ctx, "user.name"),
		UserEmail:  gitGlobalConfig(ctx, "user.email"),
		CoreEditor: gitGlobalConfig(ctx, "core.editor"),
	}
}

// gitGlobalConfig returns one global git setting, or "" when it is unset
// (git exits non-zero for a missing key).
func gitGlobalConfig(ctx context.Context, key string) string {
	value, err := proc.OutputString(ctx, "git", "config", "--global", key)
	if err != nil {
		return ""
	}
	return value
}
