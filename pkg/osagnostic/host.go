package osagnostic

import (
	"bytes"
	"context"
	"os"
	"runtime"
	"time"

	"github.com/fatih/color"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// Operating system identifiers as reported by runtime.GOOS.
const (
	goosLinux   = "linux"
	goosDarwin  = "darwin"
	goosWindows = "windows"
)

// host is the slice of the machine that configurations in this package
// touch beyond the filesystem: which OS they run on, which executables are
// on PATH, and running external commands. Production code uses defaultHost;
// tests substitute fakes so nothing is ever installed or contacted.
type host struct {
	goos           string
	lookPath       func(name string) bool
	combinedOutput func(ctx context.Context, name string, args ...string) ([]byte, error)
	hostname       func() (string, error)
	// euid is the effective user ID: 0 for root, -1 on Windows.
	euid func() int
}

func defaultHost() host {
	return host{
		goos:           runtime.GOOS,
		euid:           os.Geteuid,
		lookPath:       proc.Exists,
		combinedOutput: proc.CombinedOutput,
		hostname:       os.Hostname,
	}
}

// orDefault returns h, or defaultHost when h is the zero value (a
// configuration built as a struct literal rather than through its
// constructor).
func (h host) orDefault() host {
	if h.lookPath == nil {
		return defaultHost()
	}
	return h
}

// run executes a command with its own deadline, capped by ctx. Installers
// and network calls legitimately outlive proc.DefaultTimeout, so each call
// site states how long its command may take.
func (h host) run(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return h.combinedOutput(ctx, name, args...)
}

// paint writes text to out in the given colour. Colour is dropped
// automatically when the process is not attached to a terminal.
func paint(out *bytes.Buffer, attr color.Attribute, text string) {
	out.WriteString(color.New(attr).Sprint(text))
}
