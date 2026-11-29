package osagnostic

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExpectedDirectory_Name(t *testing.T) {
	ed := NewExpectedDirectory(filepath.Join("some", "dir"))
	if got, want := ed.Name(), "Expected Directory "+filepath.Join("some", "dir"); got != want {
		t.Errorf("Name() = %q, want %q", got, want)
	}
}

func TestExpectedDirectory_Validate_NonExistentDirectory(t *testing.T) {
	tmpDir := t.TempDir()
	nonExistentPath := filepath.Join(tmpDir, "does-not-exist")

	ed := NewExpectedDirectory(nonExistentPath)
	out, err := ed.Validate(t.Context())

	// A missing directory must fail validation: that error is what makes the
	// bootstrap install step create it.
	if !errors.Is(err, ErrDirectoryMissing) {
		t.Errorf("Validate() error = %v, want ErrDirectoryMissing", err)
	}

	output := out.String()
	if strings.Contains(output, "PRESENT") {
		t.Errorf("Validate() should not report PRESENT for non-existent directory, got: %s", output)
	}
	if !strings.Contains(output, "NOT FOUND") {
		t.Errorf("Validate() should report NOT FOUND for non-existent directory, got: %s", output)
	}
	if !strings.Contains(output, nonExistentPath) {
		t.Errorf("Validate() should name the directory, got: %s", output)
	}
}

func TestExpectedDirectory_Validate_ExistingDirectory(t *testing.T) {
	tmpDir := t.TempDir()
	existingDir := filepath.Join(tmpDir, "exists")
	if err := os.Mkdir(existingDir, 0o750); err != nil {
		t.Fatalf("Failed to create test directory: %v", err)
	}

	ed := NewExpectedDirectory(existingDir)
	out, err := ed.Validate(t.Context())

	if err != nil {
		t.Errorf("Validate() should not return error for existing directory, got: %v", err)
	}

	output := out.String()
	if !strings.Contains(output, "PRESENT") {
		t.Errorf("Validate() should report PRESENT for existing directory, got: %s", output)
	}
}

func TestExpectedDirectory_Validate_FileInsteadOfDirectory(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "file.txt")
	if err := os.WriteFile(filePath, []byte("test"), 0o600); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	ed := NewExpectedDirectory(filePath)
	out, err := ed.Validate(t.Context())

	if err == nil {
		t.Error("Validate() should return error when path is a file, not a directory")
	}
	if errors.Is(err, ErrDirectoryMissing) {
		t.Error("a conflicting file must not be reported as a missing directory")
	}

	output := out.String()
	if !strings.Contains(output, "expected directory is file") {
		t.Errorf("Validate() should report 'expected directory is file', got: %s", output)
	}
}

func TestExpectedDirectory_Install_CreatesMissingDirectory(t *testing.T) {
	target := filepath.Join(t.TempDir(), "parent", "src")
	ed := NewExpectedDirectory(target)

	out, err := ed.Install(t.Context())
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}

	info, statErr := os.Stat(target)
	if statErr != nil || !info.IsDir() {
		t.Fatalf("Install() did not create the directory: %v", statErr)
	}
	if !strings.Contains(out.String(), "Created directory "+target) {
		t.Errorf("Install() output = %q, want a 'Created directory' line", out)
	}

	if _, err = ed.Validate(t.Context()); err != nil {
		t.Errorf("Validate() after Install() = %v, want nil", err)
	}
}

func TestExpectedDirectory_Install_LeavesExistingDirectoryAlone(t *testing.T) {
	target := t.TempDir()
	marker := filepath.Join(target, "keep.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
		t.Fatalf("write marker: %v", err)
	}

	out, err := NewExpectedDirectory(target).Install(t.Context())
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if !strings.Contains(out.String(), "Directory already exists") {
		t.Errorf("Install() output = %q, want 'Directory already exists'", out)
	}
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Errorf("Install() disturbed existing contents: %v", statErr)
	}
}

func TestExpectedDirectory_Install_FailsOnConflictingFile(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "src")
	if err := os.WriteFile(filePath, []byte("in the way"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}

	out, err := NewExpectedDirectory(filePath).Install(t.Context())
	if err == nil {
		t.Fatal("Install() should fail when a file occupies the path")
	}
	if !strings.Contains(out.String(), "Failed to create "+filePath) {
		t.Errorf("Install() output = %q, want a 'Failed to create' line", out)
	}
	if content, readErr := os.ReadFile(filePath); readErr != nil || string(content) != "in the way" {
		t.Errorf("the conflicting file was modified: %q, %v", content, readErr)
	}
}

func TestExpectedDirectory_Uninstall_RemovesEmptyDirectory(t *testing.T) {
	target := filepath.Join(t.TempDir(), "src")
	if err := os.MkdirAll(target, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	if _, err := NewExpectedDirectory(target).Uninstall(t.Context()); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
		t.Errorf("directory still exists after Uninstall(): %v", statErr)
	}
}

func TestExpectedDirectory_Uninstall_MissingDirectoryIsNotAnError(t *testing.T) {
	target := filepath.Join(t.TempDir(), "never-created")

	if _, err := NewExpectedDirectory(target).Uninstall(t.Context()); err != nil {
		t.Errorf("Uninstall() error = %v, want nil", err)
	}
}

func TestExpectedDirectory_Uninstall_LeavesConflictingFileAlone(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "src")
	if err := os.WriteFile(filePath, []byte("not ours"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}

	if _, err := NewExpectedDirectory(filePath).Uninstall(t.Context()); err != nil {
		t.Errorf("Uninstall() error = %v, want nil", err)
	}
	if _, statErr := os.Stat(filePath); statErr != nil {
		t.Errorf("Uninstall() removed a file it does not own: %v", statErr)
	}
}

// Regression test: resetting bootstrap state must never destroy the user's
// work. Expected directories are places like ~/src.
func TestExpectedDirectory_Uninstall_RefusesNonEmptyDirectory(t *testing.T) {
	target := filepath.Join(t.TempDir(), "src")
	keep := filepath.Join(target, "project", "main.go")
	if err := os.MkdirAll(filepath.Dir(keep), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keep, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := NewExpectedDirectory(target).Uninstall(t.Context())

	if !errors.Is(err, ErrDirectoryNotEmpty) {
		t.Errorf("Uninstall() error = %v, want ErrDirectoryNotEmpty", err)
	}
	if _, statErr := os.Stat(keep); statErr != nil {
		t.Fatalf("Uninstall() deleted the directory's contents: %v", statErr)
	}
}
