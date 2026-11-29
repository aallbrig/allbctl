package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/outputschema"
)

// Build metadata, overridden at link time with -ldflags "-X ...".
var (
	// Version is the released version of allbctl, or "dev" for local builds.
	Version = "dev"
	// Commit is the git commit allbctl was built from.
	Commit = "unknown"
)

var versionCmd = &cobra.Command{
	Use:   argVersion,
	Short: "Print the version number of allbctl",
	Long:  `Print the version number and commit hash of allbctl`,
	Args:  noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if jsonRequested() {
			return emitJSON(cmd, outputschema.KindVersion, &output.VersionData{Version: Version, Commit: Commit})
		}
		// cmd.Printf writes to stderr; version output is data and belongs on stdout.
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "allbctl %s (commit %s)\n", Version, Commit)
		return err
	},
}

func init() {
	addOutputFlag(versionCmd.Flags())
	rootCmd.AddCommand(versionCmd)
}
