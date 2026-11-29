package cmd

import "testing"

// envLookup returns a getenv function backed by a fixed map.
func envLookup(env map[string]string) func(string) string {
	return func(key string) string { return env[key] }
}

func Test_DetectWindowsTerminal(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"Windows Terminal wins over PowerShell", map[string]string{"WT_SESSION": "id", "PSModulePath": `C:\Modules`}, "Windows Terminal"},
		{
			"PowerShell Core",
			map[string]string{"PSModulePath": `C:\Modules`, "POWERSHELL_DISTRIBUTION_CHANNEL": "MSI:Windows 10"},
			"PowerShell Core",
		},
		{"Windows PowerShell", map[string]string{"PSModulePath": `C:\Modules`}, "PowerShell"},
		{"Git Bash", map[string]string{"MSYSTEM": "MINGW64", "COMSPEC": `C:\WINDOWS\system32\cmd.exe`}, "Git Bash"},
		{"ConEmu", map[string]string{"ConEmuPID": "1234"}, "ConEmu"},
		{"cmd.exe", map[string]string{"COMSPEC": `C:\WINDOWS\system32\CMD.EXE`}, "Command Prompt (cmd.exe)"},
		{"other shell in COMSPEC", map[string]string{"COMSPEC": `C:\tools\othershell.exe`}, "Unknown Windows Terminal"},
		{"empty environment", nil, "Unknown Windows Terminal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := detectWindowsTerminal(envLookup(tt.env)); got != tt.want {
				t.Errorf("detectWindowsTerminal(%v) = %q, want %q", tt.env, got, tt.want)
			}
		})
	}
}

func Test_DetectUnixTerminal(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"TERM_PROGRAM wins", map[string]string{"TERM_PROGRAM": "iTerm.app", "KITTY_WINDOW_ID": "1", "TERM": "xterm"}, "iTerm.app"},
		{"kitty before TERM", map[string]string{"KITTY_WINDOW_ID": "1", "TERM": "xterm-kitty"}, "kitty"},
		{"alacritty by socket", map[string]string{"ALACRITTY_SOCKET": "/run/user/1000/alacritty.sock"}, "alacritty"},
		{"alacritty by log", map[string]string{"ALACRITTY_LOG": "/run/user/1000/alacritty.log"}, "alacritty"},
		{"konsole", map[string]string{"KONSOLE_VERSION": "210801"}, "konsole"},
		{"gnome-terminal", map[string]string{"GNOME_TERMINAL_SERVICE": ":1.234"}, "gnome-terminal"},
		{"TERM fallback", map[string]string{"TERM": "tmux-256color"}, "tmux-256color"},
		{"empty environment", nil, statusUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := detectUnixTerminal(envLookup(tt.env)); got != tt.want {
				t.Errorf("detectUnixTerminal(%v) = %q, want %q", tt.env, got, tt.want)
			}
		})
	}
}
