package cmd

import (
	"runtime"
	"strings"
)

// runtime.GOOS values the commands branch on.
const (
	goosLinux   = "linux"
	goosDarwin  = "darwin"
	goosWindows = "windows"

	// hostGOOS is the platform allbctl is running on.
	hostGOOS = runtime.GOOS
)

// containsAny reports whether s contains at least one of substrs.
func containsAny(s string, substrs ...string) bool {
	for _, substr := range substrs {
		if strings.Contains(s, substr) {
			return true
		}
	}
	return false
}
