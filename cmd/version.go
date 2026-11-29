package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

var (
	Version = "dev"
	Commit  = "unknown"
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print the version number of allbctl",
	Long:  `Print the version number and commit hash of allbctl`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		// cmd.Printf writes to stderr; version output is data and belongs on stdout.
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "allbctl %s (commit %s)\n", Version, Commit)
		return err
	},
}

func init() {
	rootCmd.AddCommand(versionCmd)
}
