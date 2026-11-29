package cmd

import (
	"context"
	"fmt"
	"slices"
)

// AI agent executable names that also need a dedicated version rule.
const (
	agentCopilot = "copilot"
	agentOllama  = "ollama"
	agentAider   = "aider"
)

// AIAgent represents an AI coding assistant
type AIAgent struct {
	Name    string
	Version string
}

// aiAgentNames lists the AI coding assistant executables looked up on PATH,
// in display order.
var aiAgentNames = []string{
	agentCopilot,    // GitHub Copilot CLI
	"claude",        // Claude Code
	"cursor",        // Cursor AI
	agentAider,      // Aider
	"continue",      // Continue.dev
	"cody",          // Cody (Sourcegraph)
	"tabby",         // Tabby (local AI)
	"codewhisperer", // Amazon CodeWhisperer
	agentOllama,     // Ollama (local LLM runner)
}

// aiAgentVersionRules maps an agent to the way its version output is read.
// Agents without an entry report their first output line unchanged.
var aiAgentVersionRules = map[string]versionRule{
	// "0.0.365" - just the version number
	agentCopilot: verbatimVersion,
	// "aider 0.50.0" -> "0.50.0"
	agentAider: versionAfterPrefix(agentAider + " "),
	// "ollama version is 0.13.5" -> "0.13.5"
	agentOllama:     firstMatch(versionAfterMarker("version is "), versionLikeField(versionTrimCharsV)),
	"cursor":        versionLikeField(versionTrimCharsV),
	"claude":        versionLikeField(versionTrimCharsV),
	"continue":      versionLikeField(versionTrimCharsV),
	"cody":          versionLikeField(versionTrimCharsV),
	"tabby":         versionLikeField(versionTrimCharsV),
	"codewhisperer": versionLikeField(versionTrimCharsV),
}

// detectAIAgents detects available AI coding assistants
func detectAIAgents(ctx context.Context) []AIAgent {
	var agents []AIAgent
	for _, name := range aiAgentNames {
		if exists(name) {
			agents = append(agents, AIAgent{Name: name, Version: getAIAgentVersion(ctx, name)})
		}
	}
	return agents
}

// getAIAgentVersion returns the version of an AI agent, or "" when the agent
// is unknown or its version command fails.
func getAIAgentVersion(ctx context.Context, agent string) string {
	if !slices.Contains(aiAgentNames, agent) {
		return ""
	}
	return extractAIAgentVersion(agent, toolVersionOutput(ctx, agent, versionFlag))
}

// extractAIAgentVersion extracts clean version from AI agent output
func extractAIAgentVersion(agent, output string) string {
	line := firstLineTrimmed(output)
	if line == "" {
		return ""
	}
	return applyVersionRules(aiAgentVersionRules, nil, agent, line)
}

// formatAIAgents renders the AI agents line. decorate turns an agent's
// version into the text shown in parentheses (e.g. appending an update hint).
func formatAIAgents(agents []AIAgent, decorate func(name, version string) string) string {
	if len(agents) == 0 {
		return "  No AI agents detected\n"
	}

	tools := make([]toolVersion, 0, len(agents))
	for _, agent := range agents {
		tools = append(tools, toolVersion{Label: agent.Name, Version: decorate(agent.Name, agent.Version)})
	}
	return fmt.Sprintf("  %s\n", joinToolVersions(tools))
}

// printAIAgents displays available AI coding assistants
func printAIAgents(ctx context.Context, agents []AIAgent) {
	decorate := func(name, version string) string { return withUpdateHint(ctx, name, version) }
	fmt.Print(formatAIAgents(agents, decorate))
}
