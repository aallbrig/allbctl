package cmd

import (
	"os"
	"runtime"
	"strings"
)

// terminalMarker maps an environment variable that a terminal emulator sets
// to that terminal's name.
type terminalMarker struct {
	EnvVar   string
	Terminal string
}

// unixTerminalMarkers are checked in order when TERM_PROGRAM is not set.
var unixTerminalMarkers = []terminalMarker{
	{EnvVar: "KITTY_WINDOW_ID", Terminal: "kitty"},
	{EnvVar: "ALACRITTY_SOCKET", Terminal: "alacritty"},
	{EnvVar: "ALACRITTY_LOG", Terminal: "alacritty"},
	{EnvVar: "KONSOLE_VERSION", Terminal: "konsole"},
	{EnvVar: "GNOME_TERMINAL_SERVICE", Terminal: "gnome-terminal"},
}

// detectTerminal tries to determine the terminal emulator in use
func detectTerminal() string {
	if runtime.GOOS == goosWindows {
		return detectWindowsTerminal(os.Getenv)
	}
	return detectUnixTerminal(os.Getenv)
}

// detectWindowsTerminal identifies the terminal on Windows from the
// environment read through getenv.
func detectWindowsTerminal(getenv func(string) string) string {
	if getenv("WT_SESSION") != "" {
		return "Windows Terminal"
	}

	// PSModulePath is PowerShell-specific
	if getenv("PSModulePath") != "" {
		// Distinguish between PowerShell Core and Windows PowerShell
		if getenv("POWERSHELL_DISTRIBUTION_CHANNEL") != "" {
			return "PowerShell Core"
		}
		return "PowerShell"
	}

	// MSYSTEM is set by Git Bash
	if getenv("MSYSTEM") != "" {
		return "Git Bash"
	}

	if getenv("ConEmuPID") != "" {
		return "ConEmu"
	}

	// If none of the above matched, COMSPEC tells whether this is cmd.exe
	if strings.Contains(strings.ToLower(getenv("COMSPEC")), "cmd.exe") {
		return "Command Prompt (cmd.exe)"
	}

	return "Unknown Windows Terminal"
}

// detectUnixTerminal identifies the terminal on Unix-like systems (Linux,
// macOS, ...) from the environment read through getenv.
func detectUnixTerminal(getenv func(string) string) string {
	// TERM_PROGRAM is set by many modern terminals
	if term := getenv("TERM_PROGRAM"); term != "" {
		return term
	}

	for _, marker := range unixTerminalMarkers {
		if getenv(marker.EnvVar) != "" {
			return marker.Terminal
		}
	}

	// Check TERM variable as fallback
	if term := getenv("TERM"); term != "" {
		return term
	}

	return statusUnknown
}
