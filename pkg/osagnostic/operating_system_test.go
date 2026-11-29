package osagnostic

import (
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNewOperatingSystem(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ALLBCTL_TEST_OS_VAR", "a=b")

	operatingSystem := NewOperatingSystem()

	if operatingSystem.Name != runtime.GOOS {
		t.Errorf("Name = %q, want %q", operatingSystem.Name, runtime.GOOS)
	}
	if operatingSystem.HomeDirectoryPath != home {
		t.Errorf("HomeDirectoryPath = %q, want $HOME (%q)", operatingSystem.HomeDirectoryPath, home)
	}

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if operatingSystem.CurrentWorkingDirectory != cwd {
		t.Errorf("CurrentWorkingDirectory = %q, want %q", operatingSystem.CurrentWorkingDirectory, cwd)
	}

	// A value containing "=" must survive: only the first "=" separates the
	// key from the value.
	found := false
	for _, envVar := range operatingSystem.EnvironmentVariables {
		if envVar.Key == "ALLBCTL_TEST_OS_VAR" {
			found = true
			if envVar.Value != "a=b" {
				t.Errorf("value = %q, want %q", envVar.Value, "a=b")
			}
		}
	}
	if !found {
		t.Error("EnvironmentVariables does not include a variable set for the test")
	}
}

func TestHomeDirectoryFallsBackWhenHomeIsUnset(t *testing.T) {
	fallback := t.TempDir()
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", fallback) // what os.UserHomeDir reads on Windows
	if _, err := user.Current(); err != nil && runtime.GOOS != "windows" {
		// Without cgo, some platforms resolve the account from $HOME itself.
		t.Skipf("no account database to fall back on: %v", err)
	}

	got := homeDirectory()
	if got == "" {
		t.Fatal("homeDirectory() = \"\", want a fallback from the platform or account database")
	}
	if runtime.GOOS == "windows" && got != fallback {
		t.Errorf("homeDirectory() = %q, want %%USERPROFILE%% (%q)", got, fallback)
	}
}

func TestUpdateCurrentWorkingDirectory(t *testing.T) {
	operatingSystem := &OperatingSystem{}

	// Regression: a non-empty path used to recurse until the stack overflowed.
	explicit := filepath.Join("some", "where")
	operatingSystem.UpdateCurrentWorkingDirectory(explicit)
	if operatingSystem.CurrentWorkingDirectory != explicit {
		t.Errorf("CurrentWorkingDirectory = %q, want %q", operatingSystem.CurrentWorkingDirectory, explicit)
	}

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	operatingSystem.UpdateCurrentWorkingDirectory("")
	if operatingSystem.CurrentWorkingDirectory != cwd {
		t.Errorf("CurrentWorkingDirectory = %q, want the process working directory %q",
			operatingSystem.CurrentWorkingDirectory, cwd)
	}
}

func TestCreateDirectory(t *testing.T) {
	operatingSystem := &OperatingSystem{}
	target := filepath.Join(t.TempDir(), "a", "b")

	if err := operatingSystem.CreateDirectory(target); err != nil {
		t.Fatalf("CreateDirectory() error = %v", err)
	}
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		t.Fatalf("directory was not created: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o007 != 0 {
		t.Errorf("mode = %v, want no access for other users", info.Mode().Perm())
	}

	if err = operatingSystem.CreateDirectory(target); err != nil {
		t.Errorf("CreateDirectory() on an existing directory = %v, want nil", err)
	}

	blocker := filepath.Join(t.TempDir(), "file")
	if err = os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if err = operatingSystem.CreateDirectory(filepath.Join(blocker, "child")); err == nil {
		t.Error("CreateDirectory() under a regular file should fail")
	}
}
