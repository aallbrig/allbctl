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
// Every agent falls back to the first version-like word of a line.
var aiAgentVersionRules = map[string]versionRule{
	// "0.0.365", or "GitHub Copilot CLI 0.0.408." -> "0.0.408"
	agentCopilot: versionLikeField(versionTrimCharsV),
	// "aider 0.50.0" -> "0.50.0"
	agentAider: versionAfterPrefix(agentAider + " "),
	// "ollama version is 0.13.5" -> "0.13.5". With its daemon down ollama
	// prints "Warning: could not connect to a running Ollama instance" and
	// then "Warning: client version is 0.13.5".
	agentOllama:     versionAfterMarker("version is "),
	"cursor":        versionLikeField(versionTrimCharsV),
	"claude":        versionLikeField(versionTrimCharsV),
	"continue":      versionLikeField(versionTrimCharsV),
	"cody":          versionLikeField(versionTrimCharsV),
	"tabby":         versionLikeField(versionTrimCharsV),
	"codewhisperer": versionLikeField(versionTrimCharsV),
}

// detectAIAgents detects available AI coding assistants
//
// The agents are returned in the order of aiAgentNames; their version
// commands, which are independent of each other, run concurrently.
func detectAIAgents(ctx context.Context) []AIAgent {
	var installed []string
	for _, name := range aiAgentNames {
		if exists(name) {
			installed = append(installed, name)
		}
	}
	if len(installed) == 0 {
		return nil
	}

	return mapConcurrently(ctx, statusProbeWorkers, installed, func(ctx context.Context, name string) AIAgent {
		return AIAgent{Name: name, Version: getAIAgentVersion(ctx, name)}
	})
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
	return extractToolVersion(aiAgentVersionRules, versionLikeField(versionTrimCharsV), agent, output)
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

// renderAIAgents detects the available AI coding assistants and renders
// them with their available updates.
func renderAIAgents(ctx context.Context) string {
	agents := detectAIAgents(ctx)
	return withConcurrentUpdateHints(ctx, func(describe func(name, version string) string) string {
		return formatAIAgents(agents, describe)
	})
}
