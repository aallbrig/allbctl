// Package dotfiles manages the user's dotfiles repository: cloning it,
// running its install script, and reporting on its health (uncommitted or
// unsynchronised changes, and files not symlinked into $HOME).
package dotfiles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/fatih/color"

	"github.com/aallbrig/allbctl/pkg/model"
	"github.com/aallbrig/allbctl/pkg/proc"
)

const (
	// cloneTimeout bounds `git clone` of the dotfiles repository.
	cloneTimeout = 10 * time.Minute
	// installScriptTimeout bounds the repository's own install script, which
	// may itself install packages.
	installScriptTimeout = 30 * time.Minute
)

// errNotAGitRepository is returned by Validate when LocalPath exists but
// has no .git directory.
var errNotAGitRepository = errors.New("directory exists but is not a git repository")

// commandRunner runs an external command and returns its combined output.
type commandRunner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Setup is the machine configuration for a dotfiles repository cloned to a
// local path and applied by an install script inside it.
type Setup struct {
	RepoURL   string
	LocalPath string
	// InstallScript is the script to run after cloning, relative to
	// LocalPath. Empty means there is nothing to run.
	InstallScript string
	// ModularFiles are the dotfiles expected to be symlinked from LocalPath
	// into $HOME. Defaults to DefaultModularDotfiles; override in tests.
	ModularFiles []string

	// run executes external commands; nil means proc.CombinedOutput.
	run commandRunner
}

// NewSetup returns a Setup that expects DefaultModularDotfiles to be
// symlinked into $HOME.
func NewSetup(repoURL, localPath, installScript string) *Setup {
	return &Setup{
		RepoURL:       repoURL,
		LocalPath:     localPath,
		InstallScript: installScript,
		ModularFiles:  slices.Clone(DefaultModularDotfiles),
	}
}

// Name returns the configuration's label.
func (d Setup) Name() string {
	return "Dotfiles Setup"
}

// Validate reports whether the repository is cloned. When it is, advisory
// warnings about its git state and $HOME symlinks are appended to the
// output; they never turn into an error.
func (d Setup) Validate(ctx context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")

	if _, statErr := os.Stat(d.LocalPath); errors.Is(statErr, fs.ErrNotExist) {
		paint(out, color.FgRed, "NOT CLONED")
		fmt.Fprintf(out, " %s", d.LocalPath)
		return out, model.Explain("not cloned to "+d.LocalPath, statErr)
	}

	if _, statErr := os.Stat(filepath.Join(d.LocalPath, ".git")); errors.Is(statErr, fs.ErrNotExist) {
		paint(out, color.FgYellow, "EXISTS BUT NOT A GIT REPO")
		fmt.Fprintf(out, " %s", d.LocalPath)
		return out, errNotAGitRepository
	}

	paint(out, color.FgGreen, "CLONED")
	fmt.Fprintf(out, " %s", d.LocalPath)

	// Advisory health checks: append warnings only when something is wrong.
	// These never produce an error — Install relies on a nil error here
	// meaning "the repo is cloned and is a git repo".
	appendGitWarnings(ctx, d, out)
	appendModularDotfileWarnings(d, out)

	return out, nil
}

// Install clones the repository if needed, then runs its install script.
// The script is run every time: it is expected to be idempotent.
func (d Setup) Install(ctx context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")

	validateOut, validateErr := d.Validate(ctx)
	out.WriteString(validateOut.String() + "\n")
	if validateErr == nil {
		out.WriteString("✅ Dotfiles already cloned, skipping clone\n")
	} else if err := d.clone(ctx, out); err != nil {
		return out, err
	}

	return out, d.runInstallScript(ctx, out)
}

func (d Setup) clone(ctx context.Context, out *bytes.Buffer) error {
	fmt.Fprintf(out, "Cloning %s to %s...\n", d.RepoURL, d.LocalPath)

	// "--" stops git from reading a URL or path as an option.
	output, err := d.runCommand(ctx, cloneTimeout, "git", "clone", "--", d.RepoURL, d.LocalPath)
	out.Write(output)

	if err != nil {
		paint(out, color.FgRed, "❌ Failed to clone dotfiles\n")
		return err
	}

	paint(out, color.FgGreen, "✅ Dotfiles cloned successfully\n")
	return nil
}

func (d Setup) runInstallScript(ctx context.Context, out *bytes.Buffer) error {
	if d.InstallScript == "" {
		return nil
	}

	scriptPath := filepath.Join(d.LocalPath, d.InstallScript)
	if _, statErr := os.Stat(scriptPath); errors.Is(statErr, fs.ErrNotExist) {
		fmt.Fprintf(out, "⚠️  Install script not found: %s\n", scriptPath)
		return nil
	}

	fmt.Fprintf(out, "Running install script: %s\n", d.InstallScript)

	// The script must run from the repository root. The directory and script
	// are passed as positional parameters, never spliced into the shell text.
	output, err := d.runCommand(ctx, installScriptTimeout,
		"bash", "-c", `cd -- "$1" && exec bash -- "$2"`, "bash", d.LocalPath, d.InstallScript)
	out.Write(output)

	if err != nil {
		paint(out, color.FgRed, "❌ Install script failed\n")
		return err
	}

	paint(out, color.FgGreen, "✅ Install script completed\n")
	return nil
}

// runCommand executes a command with its own deadline, capped by ctx.
func (d Setup) runCommand(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	run := d.run
	if run == nil {
		run = proc.CombinedOutput
	}
	return run(ctx, name, args...)
}

// Uninstall only explains that the clone is not removed automatically.
func (d Setup) Uninstall(_ context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	fmt.Fprintf(out, "❌ Cannot auto-uninstall dotfiles from %s - please remove manually\n", d.LocalPath)
	return out, nil
}

// paint writes text to out in the given colour. Colour is dropped
// automatically when the process is not attached to a terminal.
func paint(out *bytes.Buffer, attr color.Attribute, text string) {
	out.WriteString(color.New(attr).Sprint(text))
}
