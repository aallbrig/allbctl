package cmd

import "testing"

// versionCase is one sample of a tool's version output and the version that
// must be extracted from it.
type versionCase struct {
	tool   string
	output string
	want   string
}

func runVersionCases(t *testing.T, extract func(tool, output string) string, cases []versionCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.tool+"/"+tc.output, func(t *testing.T) {
			if got := extract(tc.tool, tc.output); got != tc.want {
				t.Errorf("extract(%q, %q) = %q, want %q", tc.tool, tc.output, got, tc.want)
			}
		})
	}
}

func Test_ExtractPackageManagerVersion(t *testing.T) {
	runVersionCases(t, extractPackageManagerVersion, []versionCase{
		{"apt", "apt 2.8.3 (amd64)", "2.8.3"},
		{"apt", "apt", ""},
		{"dnf", "dnf5 version 5.2.6.2\ndnf5 plugin API version 2.0", "5.2.6.2"},
		{"npm", "npm warn Unknown env config\n10.8.2", "10.8.2"},
		{"choco", "The term 'choco' is not recognized", ""},
		{"flatpak", "Flatpak 1.14.6", "1.14.6"},
		{"flatpak", "flatpak build 1.14.6", "1.14.6"},
		{"snap", "snap    2.63\nsnapd   2.63\nseries  16", "2.63"},
		{"pip", "pip 24.0 from /usr/lib/python3/dist-packages/pip (python 3.12)", "24.0"},
		{"npm", "10.8.2", "10.8.2"},
		{"pipx", "1.6.0", "1.6.0"},
		{"gem", "3.5.11", "3.5.11"},
		{"cargo", "cargo 1.70.0 (7c2f85da6 2023-05-31)", "1.70.0"},
		{"go", "go version go1.25.5 linux/amd64", "1.25.5"},
		{"go", "go version", ""},
		{"brew", "Homebrew 4.0.0\nHomebrew/homebrew-core (git revision abc)", "4.0.0"},
		{"brew", "4.0.0", "4.0.0"},
		{"dnf", "4.14.0\n  Installed: dnf-0:4.14.0", "4.14.0"},
		{"yum", "3.4.3", "3.4.3"},
		{"pacman", "Pacman v6.0.1 - libalpm v13.0.1", "6.0.1"},
		{"choco", "2.2.2", "2.2.2"},
		{"winget", "v1.7.10861", "v1.7.10861"},
		{"vboxmanage", "7.0.14r161095", "7.0.14r161095"},
		{"some-other-manager", "tool (1.2.3) release", "1.2.3"},
		{"some-other-manager", "no digits here", ""},
		{"npm", "   ", ""},
	})
}

func Test_ExtractVersionManagerVersion(t *testing.T) {
	runVersionCases(t, extractVersionManagerVersion, []versionCase{
		{"nvm", "0.40.3", "0.40.3"},
		{"pyenv", "pyenv 2.3.0", "2.3.0"},
		{"pyenv", "2.3.0", "2.3.0"},
		{"rbenv", "rbenv 1.2.0", "1.2.0"},
		{"jenv", "jenv 0.5.6", "0.5.6"},
		{"rustup", "rustup 1.26.0 (5af9b9484 2023-04-05)\ninfo: This is the version for the rustup toolchain manager", "1.26.0"},
		{"rustup", "unexpected", ""},
		{"asdf", "asdf version 0.16.7", "0.16.7"},
		{"asdf", "v0.14.0", "0.14.0"},
		{"asdf", "0.14.0", "0.14.0"},
		{"sdkman", "SDKMAN 5.18.2", "5.18.2"},
		{"sdkman", "script: 5.18.2\nnative: 0.4.6", "5.18.2"},
		{"sdkman", "SDKMAN!", ""},
		{"sdkman", "\nSDKMAN!\nscript: 5.19.0\nnative: 0.5.0 (macos aarch64)\n", "5.19.0"},
		{"some-other-manager", "tool v3.1.4", "3.1.4"},
		{"nvm", "", ""},
	})
}

func Test_ExtractAIAgentVersion(t *testing.T) {
	runVersionCases(t, extractAIAgentVersion, []versionCase{
		{"copilot", "0.0.365", "0.0.365"},
		{"copilot", "0.0.365\nCommit: abc1234", "0.0.365"},
		{"copilot", "GitHub Copilot CLI 0.0.408.\nRun 'copilot update' to check for updates.", "0.0.408"},
		{"copilot", "GitHub Copilot CLI", ""},
		{"aider", "aider 0.50.0", "0.50.0"},
		{"aider", "0.50.0", "0.50.0"},
		{"ollama", "ollama version is 0.13.5", "0.13.5"},
		{"ollama", "client version 0.13.5", "0.13.5"},
		{"ollama", "Warning: could not connect to a running Ollama instance\nWarning: client version is 0.13.5", "0.13.5"},
		{"ollama", "Warning: could not connect to a running Ollama instance", ""},
		{"claude", "2.1.0 (Claude Code)", "2.1.0"},
		{"cursor", "Cursor v1.2.3", "1.2.3"},
		{"cody", "no version", ""},
		{"cody", "error: not logged in", ""},
		{"unknown-agent", "tool 9.9.9", "9.9.9"},
		{"claude", "\n", ""},
	})
}

func Test_VersionRules(t *testing.T) {
	tests := []struct {
		name   string
		rule   versionRule
		line   string
		want   string
		wantOK bool
	}{
		{"verbatim", verbatimVersion, "1.2.3", "1.2.3", true},
		{"after prefix", versionAfterPrefix("Tool "), "Tool 1.2.3", "1.2.3", true},
		{"after prefix, absent", versionAfterPrefix("Tool "), "1.2.3", "1.2.3", false},
		{"second field", secondFieldAfterPrefix("tool "), "tool 1.2.3 (abc)", "1.2.3", true},
		{"second field, wrong prefix", secondFieldAfterPrefix("tool "), "other 1.2.3", "", false},
		{"second field, single word", secondFieldAfterPrefix("tool"), "tool", "", false},
		{"after marker", versionAfterMarker("version is "), "x version is 1.2.3 ", "1.2.3", true},
		{"after marker, absent", versionAfterMarker("version is "), "x 1.2.3", "", false},
		{"version-like field", versionLikeField(versionTrimCharsV), "tool (v1.2.3)", "1.2.3", true},
		{"version-like field keeps v", versionLikeField(versionTrimChars), "tool v1.2.3 4.5", "4.5", true},
		{"version-like field, none", versionLikeField(versionTrimCharsV), "tool a.b", "", false},
		{"version-like field ending a sentence", versionLikeField(versionTrimCharsV), "Tool CLI 0.0.408.", "0.0.408", true},
		{"or verbatim, match", orVerbatim(versionAfterPrefix("v")), "v1.2", "1.2", true},
		{"or verbatim, fallback", orVerbatim(versionAfterPrefix("v")), "1.2", "1.2", true},
		{"go", goToolVersion, "go version go1.25.5 linux/amd64", "1.25.5", true},
		{"go, other", goToolVersion, "gccgo 14", "", false},
		{"pacman", pacmanVersion, "Pacman v6.0.1 - libalpm v13.0.1", "6.0.1", true},
		{"pacman, other", pacmanVersion, "6.0.1", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := tt.rule(tt.line)
			if ok != tt.wantOK {
				t.Fatalf("rule(%q) matched = %v, want %v", tt.line, ok, tt.wantOK)
			}
			if ok && got != tt.want {
				t.Errorf("rule(%q) = %q, want %q", tt.line, got, tt.want)
			}
		})
	}
}

func Test_ToolVersionFormatting(t *testing.T) {
	if got := (toolVersion{Label: "npm", Version: "10.8.2"}).String(); got != "npm (10.8.2)" {
		t.Errorf("String() = %q", got)
	}
	if got := (toolVersion{Label: "npm"}).String(); got != "npm" {
		t.Errorf("String() without version = %q", got)
	}

	tools := []toolVersion{{Label: "npm", Version: "10.8.2"}, {Label: "gem"}, {Label: "go", Version: "1.25.5 → 1.26.0"}}
	if got, want := joinToolVersions(tools), "npm (10.8.2), gem, go (1.25.5 → 1.26.0)"; got != want {
		t.Errorf("joinToolVersions() = %q, want %q", got, want)
	}
	if got := joinToolVersions(nil); got != "" {
		t.Errorf("joinToolVersions(nil) = %q, want empty", got)
	}
	if got := withUpdateHint(t.Context(), "npm", ""); got != "" {
		t.Errorf("withUpdateHint with no version = %q, want empty", got)
	}
}

func Test_IsVersionLike(t *testing.T) {
	tests := map[string]bool{
		"1.2.3":             true,
		"v1.7.10861":        true,
		"7.0.14r161095":     true,
		"24":                true,
		"":                  false,
		"apt":               false,
		"version":           false,
		"1.2.3 (abc)":       false,
		"Warning: no route": false,
	}
	for input, want := range tests {
		if got := isVersionLike(input); got != want {
			t.Errorf("isVersionLike(%q) = %v, want %v", input, got, want)
		}
	}
}
