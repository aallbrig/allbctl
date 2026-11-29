package cmd

import "testing"

func TestExtractVersionNumber(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{"python", "Python 3.12.3", "3.12.3"},
		{"python lower case", "python 3.9.0", "3.9.0"},
		{"go", "go version go1.25.5 linux/amd64", "1.25.5"},
		{"rust", "rustc 1.70.0 (90c541806 2023-05-31)", "1.70.0"},
		{"node", "v18.0.0", "18.0.0"},
		{"node with a name", "Node.js v20.11.0", "20.11.0"},
		{"ruby drops the patch level", "ruby 3.0.0p0 (2020-12-25 revision 95aff21468) [x86_64-linux]", "3.0.0"},
		{"ruby without a patch level", "ruby 3.3.0 (2023-12-25 revision 5124f9ac75) [arm64-darwin23]", "3.3.0"},
		{"perl prefers the parenthesised version", "This is perl 5, version 38, subversion 2 (v5.38.2) built for x86_64-linux", "5.38.2"},
		{"perl falls back to version and subversion", "This is perl 5, version 38, subversion 2", "38.2"},
		{"php", "PHP 8.1.0 (cli) (built: Nov 23 2021 21:48:28) (NTS)", "8.1.0"},
		{"java", `java version "17.0.1" 2021-10-19 LTS`, "17.0.1"},
		{"openjdk", `openjdk version "21.0.9" 2025-10-21`, "21.0.9"},
		{"javac", "javac 17.0.1", "17.0.1"},
		{"dotnet prints a bare version", "6.0.100", "6.0.100"},
		{"surrounding whitespace is trimmed", "  8.0.404\n", "8.0.404"},
		{"swift", "Apple Swift version 5.9 (swiftlang-5.9.0.128.108 clang-1500.0.40.1)", "5.9"},
		{"ghc", "The Glorious Glasgow Haskell Compilation System, version 9.4.7", "9.4.7"},
		{"elixir", "Elixir 1.15.7 (compiled with Erlang/OTP 26)", "1.15.7"},
		{"lua", "Lua 5.4.6  Copyright (C) 1994-2023 Lua.org, PUC-Rio", "5.4.6"},
		{"dart", "Dart SDK version: 3.2.3 (stable)", "3.2.3"},
		{"quoted version in brackets", `tool [release "2.4.1"]`, "2.4.1"},
		{"nothing version-like is returned unchanged", "no version here", "no version here"},
		{"empty", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := extractVersionNumber(tt.output); got != tt.want {
				t.Errorf("extractVersionNumber(%q) = %q, want %q", tt.output, got, tt.want)
			}
		})
	}
}

func TestFormatRuntimesInline(t *testing.T) {
	plain := func(_, version string) string { return version }

	tests := []struct {
		name     string
		runtimes []RuntimeInfo
		describe func(name, version string) string
		want     string
	}{
		{"nothing detected", nil, plain, ""},
		{
			"languages keep their order, with bare versions",
			[]RuntimeInfo{
				{Name: "Python", Version: "Python 3.12.3", Category: "language"},
				{Name: "Go", Version: "go version go1.25.5 linux/amd64", Category: "language"},
			},
			plain,
			"Python (3.12.3), Go (1.25.5)",
		},
		{
			"version managers and gaming platforms are left out",
			[]RuntimeInfo{
				{Name: "nvm", Version: "0.40.3", Category: "version-manager"},
				{Name: "Go", Version: "go version go1.25.5 linux/amd64", Category: "language"},
				{Name: "Steam", Version: "Steam (installed)", Category: "gaming"},
			},
			plain,
			"Go (1.25.5)",
		},
		{
			"only non-languages detected",
			[]RuntimeInfo{{Name: "nvm", Version: "0.40.3", Category: "version-manager"}},
			plain,
			"",
		},
		{
			"the version is decorated by the caller",
			[]RuntimeInfo{{Name: "Node.js", Version: "v18.0.0", Category: "language"}},
			func(name, version string) string { return version + " → 22.11.0 (LTS) for " + name },
			"Node.js (18.0.0 → 22.11.0 (LTS) for Node.js)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatRuntimesInline(tt.runtimes, tt.describe); got != tt.want {
				t.Errorf("formatRuntimesInline() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatRuntimesOutput_Layout(t *testing.T) {
	runtimes := []RuntimeInfo{
		{Name: "Steam", Version: "Steam (installed)", Category: "gaming"},
		{Name: "Python", Version: "3.12.3", Category: "language"},
		{Name: "nvm", Version: "0.40.3", Category: "version-manager"},
	}
	want := "Languages:\n" +
		"  Python:         3.12.3\n" +
		"\n" +
		"Version Managers:\n" +
		"  nvm:            0.40.3\n" +
		"\n" +
		"Gaming Platforms:\n" +
		"  Steam:          Steam (installed)\n"
	if got := formatRuntimesOutput(runtimes); got != want {
		t.Errorf("formatRuntimesOutput() =\n%q\nwant\n%q", got, want)
	}

	if got, want := formatRuntimesOutput(runtimes[1:2]), "Languages:\n  Python:         3.12.3\n\n"; got != want {
		t.Errorf("formatRuntimesOutput(languages only) = %q, want %q", got, want)
	}
	if got, want := formatRuntimesOutput(nil), "No runtimes detected."; got != want {
		t.Errorf("formatRuntimesOutput(nil) = %q, want %q", got, want)
	}
}

func TestRuntimeChecksAreOrderedAndUnique(t *testing.T) {
	checks := getAllRuntimeChecks()
	if len(checks) == 0 || checks[0].Name != "Python" {
		t.Fatalf("getAllRuntimeChecks() should start with Python, got %+v", checks)
	}

	seen := make(map[string]bool)
	for _, check := range checks {
		if seen[check.Name] {
			t.Errorf("runtime %q is checked twice", check.Name)
		}
		seen[check.Name] = true
		if len(check.Command) == 0 {
			t.Errorf("runtime %q has no version command", check.Name)
		}
	}
}

func TestCheckRuntime(t *testing.T) {
	if got := checkRuntime(t.Context(), nil); got != "" {
		t.Errorf("checkRuntime(nil) = %q, want empty", got)
	}
	if got := checkRuntime(t.Context(), []string{"allbctl-definitely-not-a-real-command", "--version"}); got != "" {
		t.Errorf("checkRuntime(missing command) = %q, want empty", got)
	}
	// The Go toolchain is on PATH while tests run.
	if got := extractVersionNumber(checkRuntime(t.Context(), []string{"go", "version"})); got == "" {
		t.Error("checkRuntime(go version) found no version")
	}
}
