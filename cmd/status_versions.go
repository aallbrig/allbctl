package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/aallbrig/allbctl/pkg/proc"
)

const (
	// versionFlag is the flag almost every tool answers its version to.
	versionFlag = "--version"

	// versionWord is both the sub-command some tools print their version for
	// ("go version") and the label others print right before it.
	versionWord = "version"

	// versionTrimChars is the punctuation stripped from a version-like word.
	versionTrimChars = "()[]{}\"',"
	// versionTrimCharsV additionally strips a leading "v" ("v1.2.3" -> "1.2.3").
	versionTrimCharsV = versionTrimChars + "vV"
)

// versionRule extracts a version from the first line of a tool's version
// output. It reports false when the line is not in the shape it expects.
type versionRule func(line string) (string, bool)

// verbatimVersion accepts the line as it is: the tool prints only its version.
func verbatimVersion(line string) (string, bool) {
	return line, true
}

// versionAfterPrefix returns what follows prefix: "Flatpak 1.14.6" -> "1.14.6".
func versionAfterPrefix(prefix string) versionRule {
	return func(line string) (string, bool) {
		return strings.CutPrefix(line, prefix)
	}
}

// secondFieldAfterPrefix returns the second word of a line starting with
// prefix: "cargo 1.70.0 (7c2f85da6 2023-05-31)" -> "1.70.0".
func secondFieldAfterPrefix(prefix string) versionRule {
	return func(line string) (string, bool) {
		if !strings.HasPrefix(line, prefix) {
			return "", false
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return "", false
		}
		return fields[1], true
	}
}

// versionAfterMarker returns the text following marker:
// "ollama version is 0.13.5" -> "0.13.5".
func versionAfterMarker(marker string) versionRule {
	return func(line string) (string, bool) {
		parts := strings.Split(line, marker)
		if len(parts) < 2 {
			return "", false
		}
		return strings.TrimSpace(parts[1]), true
	}
}

// versionLikeField returns the first word that contains a dot and, once the
// characters in trimChars are stripped, starts with a digit.
func versionLikeField(trimChars string) versionRule {
	return func(line string) (string, bool) {
		for field := range strings.FieldsSeq(line) {
			if !strings.Contains(field, ".") {
				continue
			}
			field = strings.Trim(field, trimChars)
			if field != "" && field[0] >= '0' && field[0] <= '9' {
				return field, true
			}
		}
		return "", false
	}
}

// orVerbatim falls back to the whole line when rule does not match.
func orVerbatim(rule versionRule) versionRule {
	return func(line string) (string, bool) {
		if version, ok := rule(line); ok {
			return version, true
		}
		return line, true
	}
}

// firstMatch tries each rule in order.
func firstMatch(rules ...versionRule) versionRule {
	return func(line string) (string, bool) {
		for _, rule := range rules {
			if version, ok := rule(line); ok {
				return version, true
			}
		}
		return "", false
	}
}

// goToolVersion handles "go version go1.25.5 linux/amd64" -> "1.25.5".
func goToolVersion(line string) (string, bool) {
	if !strings.HasPrefix(line, "go version go") {
		return "", false
	}
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return "", false
	}
	return strings.TrimPrefix(fields[2], "go"), true
}

// pacmanVersion handles "Pacman v6.0.1 - libalpm v13.0.1" -> "6.0.1".
func pacmanVersion(line string) (string, bool) {
	if !strings.Contains(line, "Pacman v") {
		return "", false
	}
	for field := range strings.FieldsSeq(line) {
		if strings.HasPrefix(field, "v") && len(field) > 1 {
			return strings.TrimPrefix(field, "v"), true
		}
	}
	return "", false
}

// applyVersionRules runs the rule registered for name, then fallback, and
// finally returns the line unchanged. A nil rule or fallback is skipped.
func applyVersionRules(rules map[string]versionRule, fallback versionRule, name, line string) string {
	for _, rule := range []versionRule{rules[name], fallback} {
		if rule == nil {
			continue
		}
		if version, ok := rule(line); ok {
			return version
		}
	}
	return line
}

// firstLineTrimmed returns the first line of output without surrounding
// whitespace.
func firstLineTrimmed(output string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(output), "\n")
	return strings.TrimSpace(line)
}

// toolVersionOutput runs a tool's version command and returns its trimmed
// stdout and stderr, or "" when the command fails.
func toolVersionOutput(ctx context.Context, name string, args ...string) string {
	out, err := proc.CombinedOutput(ctx, name, args...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// toolVersion is a detected tool and the version to show next to it.
type toolVersion struct {
	Label   string
	Version string
}

// String renders "label (version)", or only the label when the version is
// unknown.
func (t toolVersion) String() string {
	if t.Version == "" {
		return t.Label
	}
	return fmt.Sprintf("%s (%s)", t.Label, t.Version)
}

// joinToolVersions renders tools as a comma-separated list.
func joinToolVersions(tools []toolVersion) string {
	parts := make([]string, 0, len(tools))
	for _, tool := range tools {
		parts = append(parts, tool.String())
	}
	return strings.Join(parts, ", ")
}

// withUpdateHint decorates a known version with the available update, if any.
func withUpdateHint(ctx context.Context, name, version string) string {
	if version == "" {
		return ""
	}
	return formatVersionWithUpdateContext(ctx, name, version)
}
