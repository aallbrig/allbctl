package dotfiles

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
)

// recordingRunner stands in for external commands: nothing is executed.
type recordingRunner struct {
	// commands is each command line that was "run", in order.
	commands [][]string
	// hadDeadline records whether each command ran with a context deadline.
	hadDeadline []bool
	// fail maps a command name to the error it should return.
	fail map[string]error
	// onClone, if set, runs when `git clone` is requested (to simulate the
	// clone appearing on disk).
	onClone func(localPath string)
}

func (r *recordingRunner) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	r.commands = append(r.commands, append([]string{name}, args...))
	_, ok := ctx.Deadline()
	r.hadDeadline = append(r.hadDeadline, ok)

	if name == "git" && r.onClone != nil {
		r.onClone(args[len(args)-1])
	}
	return []byte(name + " output\n"), r.fail[name]
}

// uncloned returns a Setup whose LocalPath does not exist yet.
func uncloned(t *testing.T, runner *recordingRunner) *Setup {
	t.Helper()
	setFakeHome(t)
	d := NewSetup("https://example.invalid/dotfiles.git", filepath.Join(t.TempDir(), "dotfiles"), "./fresh.sh")
	d.ModularFiles = nil
	d.run = runner.run
	return d
}

func writeInstallScript(t *testing.T, localPath string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(localPath, "fresh.sh"), []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatalf("write install script: %v", err)
	}
}

func TestNewSetup(t *testing.T) {
	d := NewSetup("https://example.invalid/dotfiles.git", "somewhere", "./fresh.sh")

	if d.Name() != "Dotfiles Setup" {
		t.Errorf("Name() = %q", d.Name())
	}
	if !slices.Equal(d.ModularFiles, DefaultModularDotfiles) {
		t.Errorf("ModularFiles = %v, want the defaults", d.ModularFiles)
	}
	// The defaults must be copied, not shared.
	d.ModularFiles[0] = "changed"
	if DefaultModularDotfiles[0] == "changed" {
		t.Error("NewSetup shares DefaultModularDotfiles with its caller")
	}
}

func TestInstall_ClonesThenRunsTheInstallScript(t *testing.T) {
	runner := &recordingRunner{}
	d := uncloned(t, runner)
	runner.onClone = func(localPath string) {
		if _, err := git.PlainInit(localPath, false); err != nil {
			t.Errorf("simulating clone: %v", err)
		}
		writeInstallScript(t, localPath)
	}

	out, err := d.Install(context.Background())
	if err != nil {
		t.Fatalf("Install() error = %v\n%s", err, out)
	}

	want := [][]string{
		{"git", "clone", "--", d.RepoURL, d.LocalPath},
		// Directory and script travel as positional parameters, not as
		// shell text.
		{"bash", "-c", `cd -- "$1" && exec bash -- "$2"`, "bash", d.LocalPath, "./fresh.sh"},
	}
	if len(runner.commands) != len(want) {
		t.Fatalf("commands = %q, want %q", runner.commands, want)
	}
	for i := range want {
		if !slices.Equal(runner.commands[i], want[i]) {
			t.Errorf("command %d = %q, want %q", i, runner.commands[i], want[i])
		}
		if !runner.hadDeadline[i] {
			t.Errorf("command %d ran without a deadline", i)
		}
	}
	for _, fragment := range []string{
		"NOT CLONED", "Cloning https://example.invalid/dotfiles.git to " + d.LocalPath,
		"git output", "Dotfiles cloned successfully",
		"Running install script: ./fresh.sh", "bash output", "Install script completed",
	} {
		if !strings.Contains(out.String(), fragment) {
			t.Errorf("output = %q, want it to contain %q", out, fragment)
		}
	}
}

func TestInstall_SkipsCloneWhenAlreadyCloned(t *testing.T) {
	runner := &recordingRunner{}
	d := newDotfilesUnderHome(t)
	d.run = runner.run
	writeInstallScript(t, d.LocalPath)

	out, err := d.Install(context.Background())
	if err != nil {
		t.Fatalf("Install() error = %v\n%s", err, out)
	}

	if len(runner.commands) != 1 || runner.commands[0][0] != "bash" {
		t.Errorf("commands = %q, want only the install script", runner.commands)
	}
	if !strings.Contains(out.String(), "Dotfiles already cloned, skipping clone") {
		t.Errorf("output = %q, want the skip notice", out)
	}
}

func TestInstall_StopsWhenCloneFails(t *testing.T) {
	want := errors.New("clone failed")
	runner := &recordingRunner{fail: map[string]error{"git": want}}
	d := uncloned(t, runner)

	out, err := d.Install(context.Background())

	if !errors.Is(err, want) {
		t.Fatalf("Install() error = %v, want the clone error", err)
	}
	if len(runner.commands) != 1 {
		t.Errorf("commands = %q; the install script must not run after a failed clone", runner.commands)
	}
	if !strings.Contains(out.String(), "Failed to clone dotfiles") {
		t.Errorf("output = %q, want a clone failure line", out)
	}
}

func TestInstall_WarnsWhenTheInstallScriptIsMissing(t *testing.T) {
	runner := &recordingRunner{}
	d := uncloned(t, runner)
	runner.onClone = func(localPath string) {
		if err := os.MkdirAll(filepath.Join(localPath, ".git"), 0o750); err != nil {
			t.Errorf("simulating clone: %v", err)
		}
	}

	out, err := d.Install(context.Background())

	if err != nil {
		t.Fatalf("Install() error = %v, want nil (a missing script is only a warning)", err)
	}
	if len(runner.commands) != 1 {
		t.Errorf("commands = %q, want only the clone", runner.commands)
	}
	if !strings.Contains(out.String(), "Install script not found: "+filepath.Join(d.LocalPath, "fresh.sh")) {
		t.Errorf("output = %q, want a missing-script warning", out)
	}
}

func TestInstall_ReportsInstallScriptFailure(t *testing.T) {
	want := errors.New("exit status 1")
	runner := &recordingRunner{fail: map[string]error{"bash": want}}
	d := newDotfilesUnderHome(t)
	d.run = runner.run
	writeInstallScript(t, d.LocalPath)

	out, err := d.Install(context.Background())

	if !errors.Is(err, want) {
		t.Fatalf("Install() error = %v, want the script's error", err)
	}
	if !strings.Contains(out.String(), "Install script failed") {
		t.Errorf("output = %q, want a script failure line", out)
	}
}

func TestInstall_WithoutAnInstallScriptOnlyClones(t *testing.T) {
	runner := &recordingRunner{}
	d := uncloned(t, runner)
	d.InstallScript = ""

	if _, err := d.Install(context.Background()); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(runner.commands) != 1 || runner.commands[0][1] != "clone" {
		t.Errorf("commands = %q, want only the clone", runner.commands)
	}
}

func TestRunCommand_CapsTheCallersDeadline(t *testing.T) {
	var remaining time.Duration
	d := Setup{run: func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
		deadline, _ := ctx.Deadline()
		remaining = time.Until(deadline)
		return nil, nil
	}}

	if _, err := d.runCommand(context.Background(), time.Minute, "tool"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if remaining <= 0 || remaining > time.Minute {
		t.Errorf("remaining = %v, want a deadline within one minute", remaining)
	}
}

func TestUninstall_OnlyExplains(t *testing.T) {
	runner := &recordingRunner{}
	d := newDotfilesUnderHome(t)
	d.run = runner.run

	out, err := d.Uninstall(context.Background())

	if err != nil {
		t.Errorf("Uninstall() error = %v, want nil", err)
	}
	if !strings.Contains(out.String(), "Cannot auto-uninstall dotfiles from "+d.LocalPath) {
		t.Errorf("output = %q, want a manual-removal notice", out)
	}
	if len(runner.commands) != 0 {
		t.Errorf("ran %q; Uninstall must not run anything", runner.commands)
	}
	if _, statErr := os.Stat(d.LocalPath); statErr != nil {
		t.Errorf("Uninstall() removed the clone: %v", statErr)
	}
}
