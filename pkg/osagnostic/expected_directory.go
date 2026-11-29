// Package osagnostic holds the machine configurations that behave the same
// on every operating system allbctl supports: expected directories and
// environment variables, installable command-line tools, SSH key
// registration with GitHub, and the tools referenced by shell start-up
// files.
package osagnostic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/fatih/color"

	"github.com/aallbrig/allbctl/pkg/model"
)

// defaultDirectoryPermission is deliberately world-readable: the expected
// directories are conventional workspace roots such as ~/src and ~/bin, and
// the process umask still applies.
const defaultDirectoryPermission os.FileMode = 0o755

// ErrDirectoryMissing is returned by ExpectedDirectory.Validate when the
// directory does not exist yet. It is read after the step's name, which
// carries the path: "Expected Directory /home/dev/src: does not exist".
var ErrDirectoryMissing = errors.New("does not exist")

// errDirectoryIsFile is returned by ExpectedDirectory.Validate when
// something that is not a directory has the directory's name.
var errDirectoryIsFile = errors.New("is a file, not a directory")

// ExpectedDirectory is a directory that should exist on the machine.
type ExpectedDirectory struct {
	Path       string
	Permission os.FileMode
}

// NewExpectedDirectory returns an ExpectedDirectory for path with the
// default permission.
func NewExpectedDirectory(path string) *ExpectedDirectory {
	return &ExpectedDirectory{Path: path, Permission: defaultDirectoryPermission}
}

// Name returns a label that includes the directory path.
func (e ExpectedDirectory) Name() string {
	return "Expected Directory " + e.Path
}

// Validate reports whether the directory exists. It returns an error when
// the directory is missing, cannot be inspected, or is not a directory.
func (e ExpectedDirectory) Validate(_ context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	var err error

	stat, statErr := os.Stat(e.Path)
	switch {
	case errors.Is(statErr, fs.ErrNotExist):
		paint(out, color.FgRed, "NOT FOUND")
		err = ErrDirectoryMissing
	case statErr != nil:
		paint(out, color.FgRed, "stat error")
		err = model.Explain("cannot be inspected: "+model.SystemReason(statErr), statErr)
	case !stat.IsDir():
		paint(out, color.FgRed, "expected directory is file")
		err = errDirectoryIsFile
	default:
		paint(out, color.FgGreen, "PRESENT")
	}
	fmt.Fprintf(out, " %s", e.Path)

	return out, err
}

// Install creates the directory (and any missing parents) when it does not
// already exist.
func (e ExpectedDirectory) Install(ctx context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")

	validateOut, validateErr := e.Validate(ctx)
	out.WriteString(validateOut.String() + "\n")
	if validateErr == nil {
		paint(out, color.FgGreen, "✅ Directory already exists\n")
		return out, nil
	}

	// MkdirAll keeps this idempotent.
	if err := os.MkdirAll(e.Path, e.Permission); err != nil {
		paint(out, color.FgRed, fmt.Sprintf("❌ Failed to create %s: %v\n", e.Path, err))
		return out, err
	}

	paint(out, color.FgGreen, fmt.Sprintf("✅ Created directory %s\n", e.Path))
	return out, nil
}

// ErrDirectoryNotEmpty is returned (wrapped) by Uninstall when the directory
// still has contents.
var ErrDirectoryNotEmpty = errors.New("directory is not empty")

// Uninstall removes the directory only if it is empty. A missing path, or a
// path that is not a directory, is left alone.
//
// It deliberately never deletes contents: expected directories are places
// like ~/src and ~/bin, and resetting a machine's bootstrap state must not
// be able to destroy the user's work. A non-empty directory is reported with
// ErrDirectoryNotEmpty and left exactly as it was.
func (e ExpectedDirectory) Uninstall(_ context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")

	stat, err := os.Stat(e.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return out, nil
	case err != nil:
		return out, err
	case !stat.IsDir():
		return out, nil
	}

	entries, err := os.ReadDir(e.Path)
	if err != nil {
		return out, err
	}
	if len(entries) > 0 {
		return out, fmt.Errorf("%s: %w (left untouched)", e.Path, ErrDirectoryNotEmpty)
	}

	// os.Remove, not RemoveAll: if something appears between the check and
	// here, the removal fails instead of deleting it.
	return out, os.Remove(e.Path)
}
