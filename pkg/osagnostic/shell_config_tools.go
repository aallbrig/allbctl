package osagnostic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/fatih/color"

	"github.com/aallbrig/allbctl/pkg/model"
)

// ShellConfigTools is the configuration that checks every tool referenced
// by the user's shell start-up files is installed.
type ShellConfigTools struct {
	checker *ShellConfigToolChecker
}

// NewShellConfigTools returns a ShellConfigTools for the current user's
// shell start-up files.
func NewShellConfigTools() *ShellConfigTools {
	return &ShellConfigTools{
		checker: NewShellConfigToolChecker(),
	}
}

// Name returns the configuration's label.
func (s *ShellConfigTools) Name() string {
	return "Shell Config Tools"
}

// Validate lists the referenced tools grouped by the file that references
// them, and returns an error when any is missing from PATH.
func (s *ShellConfigTools) Validate(_ context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")

	tools := s.checker.ExtractTools()
	if len(tools) == 0 {
		out.WriteString("No tools found in shell config files\n")
		return out, nil
	}

	toolsByFile := make(map[string][]ToolStatus)
	for _, tool := range tools {
		toolsByFile[tool.Source] = append(toolsByFile[tool.Source], tool)
	}

	files := make([]string, 0, len(toolsByFile))
	for file := range toolsByFile {
		files = append(files, file)
	}
	slices.Sort(files)

	homeDir := os.Getenv("HOME")
	missingCount := 0

	for _, file := range files {
		fmt.Fprintf(out, "%s:\n", displayPath(file, homeDir))

		fileTools := toolsByFile[file]
		slices.SortFunc(fileTools, func(a, b ToolStatus) int {
			return strings.Compare(a.Tool, b.Tool)
		})

		for _, tool := range fileTools {
			if tool.Available {
				paint(out, color.FgGreen, "INSTALLED")
				fmt.Fprintf(out, " %s\n", tool.Tool)
				continue
			}
			paint(out, color.FgRed, "MISSING")
			fmt.Fprintf(out, "   %s\n", tool.Tool)
			missingCount++
		}
	}

	if missingCount > 0 {
		return out, errors.New(missingToolsMessage(missingCount))
	}
	return out, nil
}

// missingToolsMessage says how many tools the shell configuration refers
// to that are not installed.
func missingToolsMessage(count int) string {
	if count == 1 {
		return "1 tool referenced in shell config is not available"
	}
	return fmt.Sprintf("%d tools referenced in shell config are not available", count)
}

// displayPath abbreviates the user's home directory to $HOME.
func displayPath(path, homeDir string) string {
	if homeDir != "" && strings.HasPrefix(path, homeDir) {
		return "$HOME" + strings.TrimPrefix(path, homeDir)
	}
	return path
}

// Install cannot install arbitrary tools: allbctl does not know which
// package provides them. It lists the missing ones and returns a
// model.ManualStepError, which callers report without treating the run as
// failed.
func (s *ShellConfigTools) Install(_ context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")

	var missingTools []string
	for _, tool := range s.checker.ExtractTools() {
		if !tool.Available {
			missingTools = append(missingTools, tool.Tool)
		}
	}

	if len(missingTools) == 0 {
		out.WriteString("All shell config tools are available\n")
		return out, nil
	}

	out.WriteString("The following tools are referenced in your shell config but not installed:\n")
	fmt.Fprintf(out, "  %s\n", strings.Join(missingTools, ", "))
	out.WriteString("\nPlease install them manually using your package manager.\n")

	return out, model.NewManualStep(fmt.Sprintf("install %s with your package manager", strings.Join(missingTools, ", ")))
}

// Uninstall only explains that there is nothing to uninstall.
func (s *ShellConfigTools) Uninstall(_ context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	out.WriteString("Shell config tools checker does not support uninstall\n")
	return out, nil
}
