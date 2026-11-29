package cmd

import (
	"fmt"
	"time"
)

// timedOutNotice says that a tool was stopped because it did not answer
// within limit, so what it would have reported is unknown.
func timedOutNotice(thing string, limit time.Duration) string {
	return fmt.Sprintf("%s: timed out after %s", thing, limit)
}

// failedNotice says that a tool was run and failed, so what it would have
// reported is unknown.
func failedNotice(thing string) string {
	return thing + ": failed, so its answer is unknown"
}

// A status subcommand asked about a tool that is absent answers with a
// one-line notice on stdout and succeeds: "git is not here" is the status
// that was asked for, not a failure. Every command words it the same way,
// "<thing>: <why there is nothing to show>", so the notices can be told
// apart from real output by people and scripts alike.

// notInstalledNotice says that the tool a command reports on is not
// installed.
func notInstalledNotice(thing string) string {
	return thing + ": not installed"
}

// notAvailableNotice says that what a command reports on does not exist on
// the given operating system (a runtime.GOOS value), installed or not.
func notAvailableNotice(thing, goos string) string {
	return fmt.Sprintf("%s: not available on %s", thing, osDisplayName(goos))
}

// osDisplayName is the name people use for a runtime.GOOS value.
func osDisplayName(goos string) string {
	switch goos {
	case goosDarwin:
		return "macOS"
	case goosWindows:
		return "Windows"
	case goosLinux:
		return "Linux"
	default:
		return goos
	}
}
