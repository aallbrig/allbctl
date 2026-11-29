package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// wmicBin is the legacy WMI command line. Current Windows 11 builds no
// longer ship it, so it is only the fallback for a host without PowerShell.
const wmicBin = "wmic"

// utf8BOM may precede the output of a PowerShell command.
const utf8BOM = "\xef\xbb\xbf"

// powershellBins are the PowerShell executables, preferred first: Windows
// PowerShell is part of every Windows installation, pwsh is PowerShell 7.
var powershellBins = []string{"powershell", "pwsh"}

// powershellExecutable returns the first PowerShell found on PATH, or "".
func powershellExecutable() string {
	for _, bin := range powershellBins {
		if exists(bin) {
			return bin
		}
	}
	return ""
}

// cimQueryScript builds the PowerShell pipeline that prints the given
// properties of every instance of a CIM class as JSON.
func cimQueryScript(class string, properties ...string) string {
	return fmt.Sprintf("Get-CimInstance -ClassName %s | Select-Object -Property %s | ConvertTo-Json -Compress",
		class, strings.Join(properties, ","))
}

// powershellOutput runs a PowerShell script and returns what it printed. It
// reports false when PowerShell is unavailable or the script fails.
func powershellOutput(ctx context.Context, script string) (string, bool) {
	bin := powershellExecutable()
	if bin == "" {
		return "", false
	}
	out, err := proc.Output(ctx, bin, "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		return "", false
	}
	return string(out), true
}

// cimInstancesJSON asks PowerShell for the given properties of every
// instance of a CIM class. It reports false when PowerShell is unavailable
// or the query fails, in which case the caller falls back to wmic.
func cimInstancesJSON(ctx context.Context, class string, properties ...string) (string, bool) {
	return powershellOutput(ctx, cimQueryScript(class, properties...))
}

// decodePowerShellJSON decodes the output of `... | ConvertTo-Json`.
// PowerShell prints nothing for an empty pipeline, a bare object for exactly
// one result and an array only for several, so all three are accepted.
func decodePowerShellJSON[T any](output string) ([]T, error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(output), utf8BOM))
	if trimmed == "" {
		return nil, nil
	}

	if strings.HasPrefix(trimmed, "[") {
		var items []T
		if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
			return nil, fmt.Errorf("decoding PowerShell JSON array: %w", err)
		}
		return items, nil
	}

	var item T
	if err := json.Unmarshal([]byte(trimmed), &item); err != nil {
		return nil, fmt.Errorf("decoding PowerShell JSON object: %w", err)
	}
	return []T{item}, nil
}

// nonEmptyLines returns the lines of output that are not blank, without
// surrounding whitespace (wmic ends its lines with CR CR LF).
func nonEmptyLines(output string) []string {
	var lines []string
	for line := range strings.SplitSeq(output, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
