package cmd

import "strings"

// versionExtractor pulls a bare version number out of one tool's
// `--version` output. ok is false when the output is not in that tool's
// format, so the next extractor gets a turn.
type versionExtractor func(output string) (version string, ok bool)

// versionExtractors are tried in order; the first match wins. The specific
// formats come first and the generic fallbacks last.
var versionExtractors = []versionExtractor{
	extractPythonVersion,
	extractGoVersion,
	extractRustVersion,
	extractNodeVersion,
	extractRubyVersion,
	extractPerlVersion,
	extractPHPVersion,
	extractJavaVersion,
	extractSwiftVersion,
	extractScalaVersion,
	extractBareVersion,
	extractDottedVersion,
}

// extractVersionNumber extracts just the version number from version output
func extractVersionNumber(versionOutput string) string {
	output := strings.TrimSpace(versionOutput)

	for _, extract := range versionExtractors {
		if version, ok := extract(output); ok {
			return version
		}
	}

	// If no pattern matches, return the output as-is
	return output
}

// secondField returns the second whitespace-separated field of output.
func secondField(output string) (string, bool) {
	parts := strings.Fields(output)
	if len(parts) < 2 {
		return "", false
	}
	return parts[1], true
}

// extractPythonVersion handles "Python 3.9.0".
func extractPythonVersion(output string) (string, bool) {
	if !strings.HasPrefix(strings.ToLower(output), "python ") {
		return "", false
	}
	return secondField(output)
}

// extractGoVersion handles "go version go1.20.0 linux/amd64".
func extractGoVersion(output string) (string, bool) {
	if !strings.HasPrefix(output, "go version go") {
		return "", false
	}
	parts := strings.Fields(output)
	if len(parts) < 3 {
		return "", false
	}
	return strings.TrimPrefix(parts[2], "go"), true
}

// extractRustVersion handles "rustc 1.70.0 (90c541806 2023-05-31)".
func extractRustVersion(output string) (string, bool) {
	if !strings.HasPrefix(output, "rustc ") {
		return "", false
	}
	return secondField(output)
}

// extractNodeVersion handles "v18.0.0" and "Node.js v18.0.0".
func extractNodeVersion(output string) (string, bool) {
	if !strings.Contains(strings.ToLower(output), "node") && !strings.HasPrefix(output, "v") {
		return "", false
	}
	for part := range strings.FieldsSeq(output) {
		if strings.HasPrefix(part, "v") && len(part) > 1 {
			return strings.TrimPrefix(part, "v"), true
		}
	}
	return "", false
}

// extractRubyVersion handles "ruby 3.0.0p0 (2020-12-25 revision 95aff21468)".
func extractRubyVersion(output string) (string, bool) {
	if !strings.HasPrefix(output, "ruby ") {
		return "", false
	}
	version, ok := secondField(output)
	if !ok {
		return "", false
	}
	// Remove patch level suffix like "p0"
	if idx := strings.Index(version, "p"); idx > 0 {
		return version[:idx], true
	}
	return version, true
}

// extractPerlVersion handles
// "This is perl 5, version 38, subversion 2 (v5.38.2) built for ...".
func extractPerlVersion(output string) (string, bool) {
	if !strings.Contains(output, "perl") {
		return "", false
	}
	// Look for version in parentheses like (v5.38.2)
	if _, after, ok := strings.Cut(output, "(v"); ok {
		if version, _, ok := strings.Cut(after, ")"); ok {
			return version, true
		}
	}
	return extractPerlSubversion(output)
}

// extractPerlSubversion builds "38.2" from "version 38, subversion 2".
func extractPerlSubversion(output string) (string, bool) {
	var versionParts []string
	for part := range strings.SplitSeq(output, ",") {
		part = strings.TrimSpace(part)
		if after, ok := strings.CutPrefix(part, "version "); ok {
			versionParts = append(versionParts, after)
		} else if after, ok := strings.CutPrefix(part, "subversion "); ok {
			versionParts = append(versionParts, after)
		}
	}
	if len(versionParts) < 2 {
		return "", false
	}
	return versionParts[0] + "." + versionParts[1], true
}

// extractPHPVersion handles "PHP 8.1.0 (cli) (built: Nov 23 2021)".
func extractPHPVersion(output string) (string, bool) {
	if !strings.HasPrefix(strings.ToUpper(output), "PHP ") {
		return "", false
	}
	return secondField(output)
}

// extractJavaVersion handles `java version "17.0.1"`,
// `openjdk version "21.0.9" 2025-10-21` and "javac 17.0.1".
func extractJavaVersion(output string) (string, bool) {
	if !strings.Contains(strings.ToLower(output), "java") {
		return "", false
	}
	parts := strings.Fields(output)
	for i, part := range parts {
		if strings.HasPrefix(part, argVersion) && i+1 < len(parts) {
			// Remove quotes
			return strings.Trim(parts[i+1], "\"'"), true
		}
	}
	return secondField(output)
}

// versionAfter returns the field that follows marker in output.
func versionAfter(output, marker string) (string, bool) {
	_, after, found := strings.Cut(output, marker)
	if !found {
		return "", false
	}
	fields := strings.Fields(after)
	if len(fields) == 0 {
		return "", false
	}
	return fields[0], true
}

// extractSwiftVersion handles "Apple Swift version 6.0.3 (...)", which
// recent toolchains prefix with "swift-driver version: 1.115.1": the
// driver's version is not the language's.
func extractSwiftVersion(output string) (string, bool) {
	return versionAfter(output, "Swift version ")
}

// extractScalaVersion handles the Scala 3 launcher, which prints its own
// version ("Scala code runner version: 1.5.4") before the language's
// ("Scala version (default): 3.6.2").
func extractScalaVersion(output string) (string, bool) {
	return versionAfter(output, scalaVersionMarker)
}

// scalaVersionMarker precedes the language version in the Scala 3
// launcher's output.
const scalaVersionMarker = "Scala version (default): "

// extractBareVersion handles output that is nothing but a version number,
// such as dotnet's "6.0.100".
func extractBareVersion(output string) (string, bool) {
	if strings.Contains(output, " ") {
		return "", false
	}
	return output, true
}

// extractDottedVersion finds the first field that looks like a version: it
// contains a dot and, once surrounding punctuation is removed, starts with
// a digit.
func extractDottedVersion(output string) (string, bool) {
	for field := range strings.FieldsSeq(output) {
		if !strings.Contains(field, ".") {
			continue
		}
		// Clean up any surrounding characters
		field = strings.Trim(field, "()[]{}\"',")
		if field != "" && field[0] >= '0' && field[0] <= '9' {
			return field, true
		}
	}
	return "", false
}
