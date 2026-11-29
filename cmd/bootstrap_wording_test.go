package cmd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aallbrig/allbctl/pkg/computersetup/dotfiles"
	"github.com/aallbrig/allbctl/pkg/model"
	"github.com/aallbrig/allbctl/pkg/osagnostic"
)

// notInPlaceLines validates configs and returns the lines `bootstrap
// status` would list under "not in place", with root written as HOME.
func notInPlaceLines(t *testing.T, root string, configs ...model.IMachineConfiguration) []string {
	t.Helper()
	err := stepFailuresError(bootstrapNotConfigured, bootstrapFailures(inspectBootstrap(t.Context(), configs)))
	if err == nil {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(err.Error(), root, "HOME"), "\n")
	if lines[0] != bootstrapNotConfigured+":" {
		t.Fatalf("first line = %q, want the summary", lines[0])
	}
	return lines[1:]
}

func TestBootstrapStatus_SaysEachMissingThingOnceInPlainWords(t *testing.T) {
	root := t.TempDir()
	const unsetVar = "ALLBCTL_TEST_BOOTSTRAP_UNSET_VARIABLE"
	if err := os.Unsetenv(unsetVar); err != nil {
		t.Fatal(err)
	}
	conflict := filepath.Join(root, "bin")
	if err := os.WriteFile(conflict, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	dotfilesSetup := dotfiles.NewSetup("https://example.test/dotfiles.git", filepath.Join(root, "src", "dotfiles"), "install.sh")
	sshKey := osagnostic.NewSSHKeyGitHubRegistration()
	sshKey.KeyPath = filepath.Join(root, ".ssh", "id_rsa.pub")

	got := notInPlaceLines(t, root,
		osagnostic.NewExpectedDirectory(filepath.Join(root, "src")),
		osagnostic.NewExpectedDirectory(conflict),
		osagnostic.NewInstallableCommand("allbctl-definitely-not-a-real-command"),
		sshKey,
		osagnostic.ExpectedEnvVar{Key: unsetVar},
		dotfilesSetup,
	)
	want := []string{
		"  - Expected Directory " + filepath.Join("HOME", "src") + ": does not exist",
		"  - Expected Directory " + filepath.Join("HOME", "bin") + ": is a file, not a directory",
		"  - Installable Command: allbctl-definitely-not-a-real-command: not found on PATH",
		"  - SSH Key GitHub Registration: no public key at " + filepath.Join("HOME", ".ssh", "id_rsa.pub"),
		"  - Envvar " + unsetVar + ": is not set",
		"  - Dotfiles Setup: not cloned to " + filepath.Join("HOME", "src", "dotfiles"),
	}
	assertText(t, strings.Join(got, "\n"), strings.Join(want, "\n"))

	for _, line := range got {
		for _, raw := range []string{"stat ", "no such file or directory", "cannot find the", "lstat "} {
			if strings.Contains(line, raw) {
				t.Errorf("line %q exposes the raw system error %q", line, raw)
			}
		}
		// Every path in this test is named exactly once per line.
		for _, path := range []string{filepath.Join("HOME", "src"), filepath.Join("HOME", ".ssh")} {
			if strings.Count(line, path) > 1 {
				t.Errorf("line %q repeats %s", line, path)
			}
		}
	}
}

// The plain wording must not cost the callers that test for the cause.
func TestBootstrapStatus_PlainErrorsKeepTheirCause(t *testing.T) {
	root := t.TempDir()

	_, err := osagnostic.NewExpectedDirectory(filepath.Join(root, "src")).Validate(t.Context())
	if !errors.Is(err, osagnostic.ErrDirectoryMissing) {
		t.Errorf("missing directory error %v is not ErrDirectoryMissing", err)
	}

	sshKey := osagnostic.NewSSHKeyGitHubRegistration()
	sshKey.KeyPath = filepath.Join(root, "id_rsa.pub")
	_, err = sshKey.Validate(t.Context())
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing key error %v does not wrap fs.ErrNotExist", err)
	}

	_, err = dotfiles.NewSetup("https://example.test/dotfiles.git", filepath.Join(root, "dotfiles"), "install.sh").Validate(t.Context())
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("uncloned dotfiles error %v does not wrap fs.ErrNotExist", err)
	}
}
