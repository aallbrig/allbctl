package cmd

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/outputschema"
)

// Values of --output.
const (
	outputText = "text"
	outputJSON = "json"

	outputFlagName = "output"
)

// outputFormat is the value of --output. It implements pflag.Value so that
// an unsupported format is rejected while the flags are parsed, as a usage
// error, before anything is gathered.
type outputFormat string

// outputFlag is the format asked for on the command line.
var outputFlag = outputFormat(outputText)

func (f *outputFormat) String() string { return string(*f) }

// Type is the placeholder shown after the flag in usage.
func (f *outputFormat) Type() string { return "format" }

// Set accepts one of the supported formats.
func (f *outputFormat) Set(value string) error {
	switch value {
	case outputText, outputJSON:
		*f = outputFormat(value)
		return nil
	default:
		return fmt.Errorf("must be %q or %q", outputText, outputJSON)
	}
}

// addOutputFlag registers -o/--output on flags.
func addOutputFlag(flags *pflag.FlagSet) {
	flags.VarP(&outputFlag, outputFlagName, "o",
		"Output format: `text|json`. json prints one JSON document (see 'allbctl schema')")
}

// jsonRequested reports whether the command was asked for --output json.
func jsonRequested() bool {
	return outputFlag == outputJSON
}

// errNoJSONOutput rejects --output json for a command that has no data to
// put in a document yet.
func errNoJSONOutput(cmd *cobra.Command) error {
	return usageErrorf("%q has no %s output", cmd.CommandPath(), outputJSON)
}

// documentMeta is the envelope's description of this run.
func documentMeta() output.Meta {
	return output.Meta{
		GeneratedAt:    time.Now(),
		AllbctlVersion: Version,
		Host:           output.Host{OS: runtime.GOOS, Arch: runtime.GOARCH},
	}
}

// emitJSON writes the document of the given kind to the command's stdout:
// exactly one JSON document followed by a newline, and nothing else. data
// is a pointer to the kind's data type in pkg/output.
func emitJSON(cmd *cobra.Command, kind outputschema.Kind, data any) error {
	encoded, err := output.Encode(kind, documentMeta(), data)
	if err != nil {
		return err
	}
	if _, err := cmd.OutOrStdout().Write(encoded); err != nil {
		return fmt.Errorf("writing the %s document: %w", kind, err)
	}
	return nil
}

// knownString is output.String for the values the text output marks as
// unknown.
func knownString(s string) *string {
	return output.String(s, statusUnknown)
}

// updateData converts an available update for the document; nil when there
// is none.
func updateData(update *UpdateInfo) *output.Update {
	if update == nil || update.Available == "" || update.Available == update.Current {
		return nil
	}
	return &output.Update{Version: update.Available, LTS: update.IsLTS}
}

// leadingFloat parses the number that starts a measurement such as
// "5.18 GHz" or "866.7 Mbps". It returns nil when there is none.
func leadingFloat(measurement string) *float64 {
	fields := strings.Fields(measurement)
	if len(fields) == 0 {
		return nil
	}
	value, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return nil
	}
	return &value
}

// leadingInt parses the whole number that starts a measurement such as
// "-52 dBm" or "210 MHz". It returns nil when there is none.
func leadingInt(measurement string) *int {
	fields := strings.Fields(measurement)
	if len(fields) == 0 {
		return nil
	}
	value, err := strconv.Atoi(fields[0])
	if err != nil {
		return nil
	}
	return &value
}
