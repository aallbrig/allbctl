package osagnostic

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// ToolStatus is one tool referenced by a shell start-up file.
type ToolStatus struct {
	Tool      string
	Available bool
	Source    string // Which config file referenced it
}

// ShellConfigToolChecker finds the external tools a user's shell start-up
// files invoke and reports which of them are missing from PATH.
type ShellConfigToolChecker struct {
	configPaths []string
	lookPath    func(name string) bool
}

// toolPatterns are the shell constructs that name a tool the config depends
// on. Each captures the tool name in group 1.
var toolPatterns = []*regexp.Regexp{
	// $(command ...) - command substitution; also covers eval "$(command ...)"
	// and export PATH=$PATH:$(command ...)
	regexp.MustCompile(`\$\(([a-zA-Z0-9_-]+)`),
	// `command ...` - backtick command substitution
	regexp.MustCompile("`([a-zA-Z0-9_-]+)"),
	// which command, type command
	regexp.MustCompile(`(?:which|type)\s+([a-zA-Z0-9_-]+)`),
	// command -v command
	regexp.MustCompile(`command\s+-v\s+([a-zA-Z0-9_-]+)`),
	// source <(command ...)
	regexp.MustCompile(`source\s+<\(([a-zA-Z0-9_-]+)`),
}

// commonCommands are shell builtins, keywords and ubiquitous utilities that
// are never worth reporting as a dependency.
var commonCommands = map[string]bool{
	// Core shell builtins
	"echo": true, "cd": true, "ls": true, "cat": true, "grep": true,
	"sed": true, "awk": true, "find": true, "sort": true, "uniq": true,
	"head": true, "tail": true, "tr": true, "cut": true, "wc": true,
	"chmod": true, "chown": true, "mkdir": true, "rm": true, "cp": true,
	"mv": true, "ln": true, "touch": true, "which": true, "command": true,
	"type": true, "alias": true, "export": true, "source": true, "test": true,
	"true": true, "false": true, "printf": true, "read": true, "eval": true,
	"exec": true, "bash": true, "zsh": true, "sh": true, "env": true,
	"set": true, "unset": true, "shift": true, "return": true, "exit": true,
	"local": true, "declare": true, "typeset": true, "readonly": true,
	// Zsh specific
	"autoload": true, "compinit": true, "bashcompinit": true,
	// Bash specific
	"shopt": true, "complete": true, "history": true, "bind": true,
	// Common utilities
	"tput": true, "dircolors": true, "yes": true, "watch": true,
	// Keywords and variables (common false positives)
	"if": true, "then": true, "else": true, "elif": true, "fi": true,
	"case": true, "esac": true, "for": true, "while": true, "do": true,
	"done": true, "function": true, "select": true, "time": true, "until": true,
	"SHELL": true, "PATH": true, "HOME": true, "USER": true, "TERM": true,
}

// NewShellConfigToolChecker returns a checker for the shell start-up files
// that exist in the current user's home directory.
func NewShellConfigToolChecker() *ShellConfigToolChecker {
	return newShellConfigToolChecker(homeDirectory(), proc.Exists)
}

func newShellConfigToolChecker(homeDir string, lookPath func(name string) bool) *ShellConfigToolChecker {
	configFiles := []string{
		filepath.Join(homeDir, ".zshrc"),
		filepath.Join(homeDir, ".bashrc"),
		filepath.Join(homeDir, ".bash_profile"),
		filepath.Join(homeDir, ".profile"),
		filepath.Join(homeDir, ".config", "fish", "config.fish"),
	}

	var existingConfigs []string
	for _, path := range configFiles {
		if _, err := os.Stat(path); err == nil {
			existingConfigs = append(existingConfigs, path)
		}
	}

	return &ShellConfigToolChecker{
		configPaths: existingConfigs,
		lookPath:    lookPath,
	}
}

// ExtractTools returns every tool referenced by the shell start-up files,
// sorted by name. A tool referenced from several files is attributed to the
// first file that mentions it.
func (c *ShellConfigToolChecker) ExtractTools() []ToolStatus {
	sources := make(map[string]string) // tool -> config file (full path)

	for _, configPath := range c.configPaths {
		for _, tool := range c.toolsInFile(configPath) {
			if _, seen := sources[tool]; !seen {
				sources[tool] = configPath
			}
		}
	}

	results := make([]ToolStatus, 0, len(sources))
	for tool, source := range sources {
		results = append(results, ToolStatus{
			Tool:      tool,
			Available: c.isToolAvailable(tool),
			Source:    source,
		})
	}
	slices.SortFunc(results, func(a, b ToolStatus) int {
		return strings.Compare(a.Tool, b.Tool)
	})

	return results
}

// toolsInFile returns the reportable tools referenced by one config file.
// A file that cannot be read contributes nothing.
func (c *ShellConfigToolChecker) toolsInFile(configPath string) []string {
	content, err := os.ReadFile(filepath.Clean(configPath))
	if err != nil {
		return nil
	}

	var tools []string
	scanner := bufio.NewScanner(strings.NewReader(string(content)))
	for scanner.Scan() {
		for _, tool := range c.extractToolsFromLine(scanner.Text()) {
			if !commonCommands[tool] {
				tools = append(tools, tool)
			}
		}
	}
	return tools
}

// extractToolsFromLine returns the distinct tool names one line of shell
// refers to. Comments and blank lines yield nothing.
func (c *ShellConfigToolChecker) extractToolsFromLine(line string) []string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return nil
	}

	var tools []string
	for _, pattern := range toolPatterns {
		for _, match := range pattern.FindAllStringSubmatch(line, -1) {
			if tool := match[1]; !slices.Contains(tools, tool) {
				tools = append(tools, tool)
			}
		}
	}
	return tools
}

func (c *ShellConfigToolChecker) isToolAvailable(tool string) bool {
	if c.lookPath == nil {
		return proc.Exists(tool)
	}
	return c.lookPath(tool)
}
