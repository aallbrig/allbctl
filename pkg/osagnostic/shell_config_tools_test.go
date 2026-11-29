package osagnostic

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aallbrig/allbctl/pkg/model"
)

// writeShellConfig writes a shell start-up file under a fake home directory.
func writeShellConfig(t *testing.T, home, name, content string) string {
	t.Helper()
	path := filepath.Join(home, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

// checkerFor builds a checker over a fake home in which only the named
// tools are "installed".
func checkerFor(home string, installed ...string) *ShellConfigToolChecker {
	return newShellConfigToolChecker(home, func(name string) bool {
		return slices.Contains(installed, name)
	})
}

func TestNewShellConfigToolChecker_OnlyKeepsExistingFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	zshrc := writeShellConfig(t, home, ".zshrc", "")
	fish := writeShellConfig(t, home, filepath.Join(".config", "fish", "config.fish"), "")

	checker := NewShellConfigToolChecker()

	if want := []string{zshrc, fish}; !slices.Equal(checker.configPaths, want) {
		t.Errorf("configPaths = %v, want %v", checker.configPaths, want)
	}
}

func TestExtractTools(t *testing.T) {
	home := t.TempDir()
	zshrc := writeShellConfig(t, home, ".zshrc", strings.Join([]string{
		"# $(ignored-in-comment)",
		`eval "$(starship init zsh)"`,
		"export PATH=$PATH:$(go env GOPATH)/bin",
		"if command -v tmux &> /dev/null; then echo hi; fi",
		"alias ll='ls -la'",
		"source <(kubectl completion zsh)",
	}, "\n"))
	bashrc := writeShellConfig(t, home, ".bashrc", strings.Join([]string{
		`eval "$(starship init bash)"`, // already attributed to .zshrc
		"which fzf > /dev/null",
		"echo `direnv hook bash`",
	}, "\n"))

	got := checkerFor(home, "go", "tmux", "fzf").ExtractTools()

	want := []ToolStatus{
		{Tool: "direnv", Available: false, Source: bashrc},
		{Tool: "fzf", Available: true, Source: bashrc},
		{Tool: "go", Available: true, Source: zshrc},
		{Tool: "kubectl", Available: false, Source: zshrc},
		{Tool: "starship", Available: false, Source: zshrc},
		{Tool: "tmux", Available: true, Source: zshrc},
	}
	if !slices.Equal(got, want) {
		t.Errorf("ExtractTools() =\n  %+v\nwant\n  %+v", got, want)
	}
}

func TestExtractTools_UnreadableConfigIsSkipped(t *testing.T) {
	checker := &ShellConfigToolChecker{
		configPaths: []string{filepath.Join(t.TempDir(), "vanished")},
		lookPath:    func(string) bool { return true },
	}

	if got := checker.ExtractTools(); len(got) != 0 {
		t.Errorf("ExtractTools() = %+v, want nothing for an unreadable file", got)
	}
}

func TestShellConfigTools_Name(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	if got := NewShellConfigTools().Name(); got != "Shell Config Tools" {
		t.Errorf("Name() = %q", got)
	}
}

func TestShellConfigTools_NoConfigFiles(t *testing.T) {
	tools := &ShellConfigTools{checker: checkerFor(t.TempDir())}

	out, err := tools.Validate(t.Context())
	if err != nil {
		t.Errorf("Validate() error = %v, want nil", err)
	}
	if got, want := out.String(), "No tools found in shell config files\n"; got != want {
		t.Errorf("Validate() output = %q, want %q", got, want)
	}

	out, err = tools.Install(t.Context())
	if err != nil {
		t.Errorf("Install() error = %v, want nil", err)
	}
	if got, want := out.String(), "All shell config tools are available\n"; got != want {
		t.Errorf("Install() output = %q, want %q", got, want)
	}
}

func TestMissingToolsMessage(t *testing.T) {
	for count, want := range map[int]string{
		1: "1 tool referenced in shell config is not available",
		2: "2 tools referenced in shell config are not available",
	} {
		if got := missingToolsMessage(count); got != want {
			t.Errorf("missingToolsMessage(%d) = %q, want %q", count, got, want)
		}
	}
}

func TestShellConfigTools_Validate_GroupsByFileAndCountsMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeShellConfig(t, home, ".zshrc", "eval \"$(starship init zsh)\"\nwhich fzf\n")
	writeShellConfig(t, home, ".bashrc", "command -v direnv\n")
	tools := &ShellConfigTools{checker: checkerFor(home, "fzf")}

	out, err := tools.Validate(t.Context())

	if err == nil || !strings.Contains(err.Error(), "2 tools referenced in shell config are not available") {
		t.Errorf("Validate() error = %v, want it to count 2 missing tools", err)
	}
	// Files are sorted by path and shown relative to $HOME; tools are sorted
	// within each file.
	want := "$HOME" + string(filepath.Separator) + ".bashrc:\n" +
		"MISSING   direnv\n" +
		"$HOME" + string(filepath.Separator) + ".zshrc:\n" +
		"INSTALLED fzf\n" +
		"MISSING   starship\n"
	if got := out.String(); got != want {
		t.Errorf("Validate() output =\n%s\nwant\n%s", got, want)
	}
}

func TestShellConfigTools_Validate_AllAvailable(t *testing.T) {
	home := t.TempDir()
	writeShellConfig(t, home, ".profile", "which fzf\n")
	tools := &ShellConfigTools{checker: checkerFor(home, "fzf")}

	if _, err := tools.Validate(t.Context()); err != nil {
		t.Errorf("Validate() error = %v, want nil", err)
	}
	if _, err := tools.Install(t.Context()); err != nil {
		t.Errorf("Install() error = %v, want nil", err)
	}
}

func TestShellConfigTools_Install_ListsMissingTools(t *testing.T) {
	home := t.TempDir()
	writeShellConfig(t, home, ".bash_profile", "which fzf\ncommand -v direnv\nwhich go\n")
	tools := &ShellConfigTools{checker: checkerFor(home, "go")}

	out, err := tools.Install(t.Context())

	// allbctl does not know which package provides an arbitrary tool, so
	// this is something for the user to do, not an install that failed.
	instruction, ok := model.ManualInstruction(err)
	if !ok {
		t.Fatalf("Install() error = %v, want a manual step", err)
	}
	if want := "install direnv, fzf with your package manager"; instruction != want {
		t.Errorf("instruction = %q, want %q", instruction, want)
	}
	if !strings.Contains(out.String(), "  direnv, fzf\n") {
		t.Errorf("Install() output = %q, want the missing tools listed in order", out)
	}
}

func TestShellConfigTools_Uninstall(t *testing.T) {
	tools := &ShellConfigTools{checker: checkerFor(t.TempDir())}

	out, err := tools.Uninstall(t.Context())
	if err != nil {
		t.Errorf("Uninstall() error = %v, want nil", err)
	}
	if !strings.Contains(out.String(), "does not support uninstall") {
		t.Errorf("Uninstall() output = %q", out)
	}
}

func TestDisplayPath(t *testing.T) {
	home := filepath.Join("home", "someone")

	if got, want := displayPath(filepath.Join(home, ".zshrc"), home), "$HOME"+string(filepath.Separator)+".zshrc"; got != want {
		t.Errorf("displayPath() = %q, want %q", got, want)
	}
	if got, want := displayPath(filepath.Join("etc", "profile"), home), filepath.Join("etc", "profile"); got != want {
		t.Errorf("displayPath() = %q, want %q", got, want)
	}
	if got, want := displayPath(filepath.Join(home, ".zshrc"), ""), filepath.Join(home, ".zshrc"); got != want {
		t.Errorf("displayPath() with no home = %q, want %q", got, want)
	}
}
