// Package status renders small, self-contained facts about the host
// (hostname, operating system, package manager, directories, environment
// variables) for allbctl's status output.
package status

import (
	"bytes"
	"fmt"
	"os"
	"runtime"
)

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
