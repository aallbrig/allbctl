package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aallbrig/allbctl/pkg/outputschema"
)

var schemaAllFlag bool

// schemaEnvelope is the argument that prints the definitions every kind's
// schema refers to. It is not a kind: no document has it.
const schemaEnvelope = "envelope"

var schemaCmd = &cobra.Command{
	Use:   "schema [kind]",
	Short: "Print the JSON Schema of allbctl's JSON output",
	Long: `Print the JSON Schema (draft 2020-12) of the documents printed by --output json.

Every document has the same envelope:

  {
    "apiVersion": "allbctl/v1",
    "kind": "<Kind>",
    "generatedAt": "<RFC 3339 timestamp, UTC>",
    "allbctlVersion": "<version>",
    "host": {"os": "...", "arch": "..."},
    "data": { ... }
  }

and "kind" says which command produced it and what "data" holds. Without an
argument, the kinds are listed one per line. With a kind (its case does not
matter), that kind's schema is printed. A kind's schema refers to the
envelope fields by $ref; "allbctl schema envelope" prints those shared
definitions. With --all, every schema is printed as one self-contained
bundle that validates a document of any kind without fetching anything.

Changes within apiVersion allbctl/v1 are additive; a breaking change gets a
new apiVersion. The schemas forbid unknown properties, so validate against
the schema of the allbctl version that produced the document, which is what
this command prints.

The same files are published at ` + outputschema.BaseURL + `

Examples:
  allbctl schema                         # List the kinds
  allbctl schema StatusPorts             # Schema of 'allbctl status ports --output json'
  allbctl schema envelope                # The definitions every schema shares
  allbctl schema --all > bundle.json     # Every schema in one file
  allbctl status ports --output json | jq '.data.listeners[] | select(.protocol == "tcp") | .port'`,
	Args: atMostOneArg,
	RunE: func(cmd *cobra.Command, args []string) error {
		content, err := schemaOutput(args, schemaAllFlag)
		if err != nil {
			return err
		}
		if _, err := cmd.OutOrStdout().Write(content); err != nil {
			return fmt.Errorf("writing the schema: %w", err)
		}
		return nil
	},
}

// schemaOutput is what `allbctl schema` prints for its arguments: the list
// of kinds, one kind's schema, or with all, the bundle.
func schemaOutput(args []string, all bool) ([]byte, error) {
	switch {
	case all && len(args) > 0:
		return nil, usageErrorf("--all prints every schema: it cannot be combined with the kind %q", args[0])
	case all:
		return outputschema.Bundle()
	case len(args) == 0:
		return []byte(strings.Join(kindNames(), "\n") + "\n"), nil
	case strings.EqualFold(args[0], schemaEnvelope):
		return outputschema.File(outputschema.EnvelopeFile)
	}

	kind, err := outputschema.Lookup(args[0])
	if err != nil {
		return nil, usageErrorf("unknown kind %q (kinds: %s; shared definitions: %s)",
			args[0], strings.Join(kindNames(), ", "), schemaEnvelope)
	}
	return outputschema.Schema(kind)
}

func kindNames() []string {
	kinds := outputschema.Kinds()
	names := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		names = append(names, string(kind))
	}
	return names
}

func init() {
	schemaCmd.Flags().BoolVar(&schemaAllFlag, "all", false, "Print every schema as one bundle")
	rootCmd.AddCommand(schemaCmd)
}
