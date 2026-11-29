package cmd

import "testing"

func Test_FormatAIAgents(t *testing.T) {
	plain := func(_, version string) string { return version }

	if got, want := formatAIAgents(nil, plain), "  No AI agents detected\n"; got != want {
		t.Errorf("formatAIAgents(nil) = %q, want %q", got, want)
	}

	agents := []AIAgent{
		{Name: "copilot", Version: "0.0.365"},
		{Name: "cursor"},
		{Name: "ollama", Version: "0.13.5"},
	}
	if got, want := formatAIAgents(agents, plain), "  copilot (0.0.365), cursor, ollama (0.13.5)\n"; got != want {
		t.Errorf("formatAIAgents() = %q, want %q", got, want)
	}

	withUpdate := func(name, version string) string {
		if name == "ollama" {
			return version + " → 0.14.0"
		}
		return version
	}
	if got, want := formatAIAgents(agents, withUpdate), "  copilot (0.0.365), cursor, ollama (0.13.5 → 0.14.0)\n"; got != want {
		t.Errorf("formatAIAgents() with update hint = %q, want %q", got, want)
	}
}

func Test_AIAgentVersionRulesCoverKnownAgents(t *testing.T) {
	known := make(map[string]bool, len(aiAgentNames))
	for _, name := range aiAgentNames {
		if known[name] {
			t.Errorf("AI agent %q is listed twice", name)
		}
		known[name] = true
	}
	for name := range aiAgentVersionRules {
		if !known[name] {
			t.Errorf("version rule for unlisted AI agent %q", name)
		}
	}
}

func Test_GetAIAgentVersion_UnknownAgentIsNotExecuted(t *testing.T) {
	if got := getAIAgentVersion(t.Context(), "unknown-agent-xyz"); got != "" {
		t.Errorf("getAIAgentVersion(unknown) = %q, want empty", got)
	}
}
