// Package status renders small, self-contained facts about the host
// (hostname, operating system, package manager, directories, environment
// variables) for allbctl's status output.
package status

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/fatih/color"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// CheckForDirectory writes one line to w reporting whether dirToFind exists
// under dir: "Present", "Missing", "Not Directory", or "Unreadable" when it
// cannot be inspected. The error from inspecting the path, if any, is
// returned as well.
func CheckForDirectory(w *bytes.Buffer, dir string, dirToFind string) error {
	targetDirectory := filepath.Join(dir, dirToFind)
	fmt.Fprintf(w, "%-30s", targetDirectory)
	w.WriteString(" ")

	dirStat, err := os.Stat(targetDirectory)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		paint(w, color.FgRed, "Missing")
	case err != nil:
		paint(w, color.FgRed, "Unreadable")
	case dirStat.IsDir():
		paint(w, color.FgGreen, "Present")
	default:
		paint(w, color.FgRed, "Not Directory")
	}

	w.WriteString("\n")
	return err
}

var goos = runtime.GOOS

// SystemInfo outputs basic system information
func SystemInfo(buf *bytes.Buffer) error {
	hostname, err := os.Hostname()
	if err != nil {
		return err
	}

	fmt.Fprintf(buf, "Hostname:         %s\n", hostname)
	buf.WriteString("Operating System: ")

	switch goos {
	case "windows":
		buf.WriteString("Windows")
	case "darwin":
		buf.WriteString("MAC OS")
	case "linux":
		buf.WriteString("Linux")
	default:
		buf.WriteString(goos)
	}
	buf.WriteString("\n")

	return nil
}

// PackageManager adds package manager information to output
func PackageManager(buf *bytes.Buffer) error {
	var packageManagerCommand string
	buf.WriteString("Package Manager ")

	switch goos {
	case "windows":
		buf.WriteString("Chocolatey: ")
		packageManagerCommand = "choco"
	case "darwin":
		buf.WriteString("Homebrew: ")
		packageManagerCommand = "brew"
	case "linux":
		// Assume Ubuntu
		buf.WriteString("Apt-Get: ")
		packageManagerCommand = "apt-get"
	default:
		fmt.Fprintf(buf, "%s: ", goos)
	}

	if packageManagerCommand != "" && proc.Exists(packageManagerCommand) {
		paint(buf, color.FgGreen, "Present")
	} else {
		paint(buf, color.FgRed, "Missing")
	}

	buf.WriteString("\n")
	return nil
}

// paint writes text to out in the given colour. Colour is dropped
// automatically when the process is not attached to a terminal.
func paint(out *bytes.Buffer, attr color.Attribute, text string) {
	out.WriteString(color.New(attr).Sprint(text))
}
