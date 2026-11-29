package status

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// setGOOS overrides the operating system the package believes it runs on
// for the duration of a test.
func setGOOS(t *testing.T, value string) {
	t.Helper()
	original := goos
	goos = value
	t.Cleanup(func() { goos = original })
}

func Test_MissingStatusForDirectory(t *testing.T) {
	tempDir := t.TempDir()

	stringBuf := bytes.NewBufferString("")
	err := CheckForDirectory(stringBuf, tempDir, "src")

	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want a not-exist error", err)
	}
	if !strings.Contains(stringBuf.String(), "Missing") {
		t.Errorf("output = %q, want it to report Missing", stringBuf)
	}
}

func Test_PresentStatusForDirectory(t *testing.T) {
	tempDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(tempDir, "src"), 0o750); err != nil {
		t.Fatalf("creating preexisting directory: %v", err)
	}

	stringBuf := bytes.NewBufferString("")
	if err := CheckForDirectory(stringBuf, tempDir, "src"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if !strings.Contains(stringBuf.String(), "Present") {
		t.Errorf("output = %q, want it to report Present", stringBuf)
	}
	if !strings.Contains(stringBuf.String(), filepath.Join(tempDir, "src")) {
		t.Errorf("output = %q, want it to include the directory path", stringBuf)
	}
}

func Test_NotDirectoryStatusForFile(t *testing.T) {
	tempDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tempDir, "src"), []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("creating file: %v", err)
	}

	stringBuf := bytes.NewBufferString("")
	if err := CheckForDirectory(stringBuf, tempDir, "src"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if !strings.Contains(stringBuf.String(), "Not Directory") {
		t.Errorf("output = %q, want it to report Not Directory", stringBuf)
	}
}

func Test_UnreadableStatusWhenPathCannotBeInspected(t *testing.T) {
	tempDir := t.TempDir()
	// A path that runs *through* a regular file cannot be inspected; the
	// failure is ENOTDIR rather than "does not exist".
	if err := os.WriteFile(filepath.Join(tempDir, "file"), []byte("x"), 0o600); err != nil {
		t.Fatalf("creating file: %v", err)
	}

	stringBuf := bytes.NewBufferString("")
	err := CheckForDirectory(stringBuf, tempDir, filepath.Join("file", "src"))
	if err == nil {
		t.Fatal("expected an error for a path through a regular file")
	}
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("this platform reports the path as not existing (%v)", err)
	}

	if !strings.Contains(stringBuf.String(), "Unreadable") {
		t.Errorf("output = %q, want it to report Unreadable", stringBuf)
	}
}

func Test_SystemInfo(t *testing.T) {
	testCases := []struct {
		goos     string
		expected string
	}{
		{"windows", "Windows"},
		{"darwin", "MAC OS"},
		{"linux", "Linux"},
		{"random", "random"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.goos, func(t *testing.T) {
			setGOOS(t, testCase.goos)

			stringBuf := bytes.NewBufferString("")
			if err := SystemInfo(stringBuf); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(stringBuf.String(), "Operating System: "+testCase.expected+"\n") {
				t.Errorf("Expected %q to contain %s", stringBuf, testCase.expected)
			}
			if !strings.Contains(stringBuf.String(), "Hostname:") {
				t.Errorf("Expected %q to contain a Hostname line", stringBuf)
			}
		})
	}
}

var packageManagerCases = []struct {
	goos     string
	expected string
	command  string
}{
	{"windows", "Chocolatey", "choco"},
	{"darwin", "Homebrew", "brew"},
	{"linux", "Apt-Get", "apt-get"},
}

func Test_PackageManagerPresent(t *testing.T) {
	for _, testCase := range packageManagerCases {
		t.Run(testCase.goos, func(t *testing.T) {
			// PATH holds only a stand-in executable for the package manager.
			tempDir := t.TempDir()
			t.Setenv("PATH", tempDir)
			filename := testCase.command
			if runtime.GOOS == "windows" {
				filename += ".exe"
			}
			if err := os.WriteFile(filepath.Join(tempDir, filename), []byte(""), 0o700); err != nil {
				t.Fatalf("creating stand-in executable: %v", err)
			}
			setGOOS(t, testCase.goos)

			stringBuf := bytes.NewBufferString("")
			if err := PackageManager(stringBuf); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(stringBuf.String(), testCase.expected) {
				t.Errorf("Expected %q to contain package manager %s", stringBuf, testCase.expected)
			}
			if !strings.Contains(stringBuf.String(), "Present") {
				t.Errorf("Expected %q to report %s as Present", stringBuf, testCase.command)
			}
		})
	}
}

func Test_PackageManagerMissing(t *testing.T) {
	for _, testCase := range packageManagerCases {
		t.Run(testCase.goos, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir())
			setGOOS(t, testCase.goos)

			stringBuf := bytes.NewBufferString("")
			if err := PackageManager(stringBuf); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(stringBuf.String(), "Missing") {
				t.Errorf("Expected %q to report %s as Missing", stringBuf, testCase.command)
			}
		})
	}
}

func Test_PackageManagerUnknownOperatingSystem(t *testing.T) {
	setGOOS(t, "plan9")

	stringBuf := bytes.NewBufferString("")
	if err := PackageManager(stringBuf); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := stringBuf.String(), "Package Manager plan9: Missing\n"; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}
