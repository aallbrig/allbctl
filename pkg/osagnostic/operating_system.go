package osagnostic

import (
	"os"
	"os/user"
	"runtime"
	"strings"
)

// EnvVar is one KEY=VALUE pair from the process environment.
type EnvVar struct {
	Key   string
	Value string
}

// OperatingSystem is a snapshot of the facts about the host that the rest
// of allbctl keys its behaviour on.
type OperatingSystem struct {
	// Name is runtime.GOOS: "linux", "darwin", "windows", ...
	Name string
	// HomeDirectoryPath is the current user's home directory, or empty when
	// it cannot be determined.
	HomeDirectoryPath       string
	CurrentWorkingDirectory string
	EnvironmentVariables    []*EnvVar
}

// NewOperatingSystem captures the current process's view of the host.
func NewOperatingSystem() *OperatingSystem {
	operatingSystem := &OperatingSystem{
		Name:              runtime.GOOS,
		HomeDirectoryPath: homeDirectory(),
	}
	operatingSystem.UpdateCurrentWorkingDirectory("")
	operatingSystem.setEnvironmentVariables()
	return operatingSystem
}

// homeDirectory resolves the user's home directory. $HOME wins on every
// platform (Git Bash and WSL interop set it on Windows too); then the
// platform default; then the account database, for minimal environments
// such as cron where $HOME is unset.
func homeDirectory() string {
	if home := os.Getenv("HOME"); home != "" {
		return home
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	if current, err := user.Current(); err == nil {
		return current.HomeDir
	}
	return ""
}

// UpdateCurrentWorkingDirectory records path as the working directory. An
// empty path means "ask the operating system"; if that fails the previous
// value is kept.
func (o *OperatingSystem) UpdateCurrentWorkingDirectory(path string) {
	if path != "" {
		o.CurrentWorkingDirectory = path
		return
	}
	if cwd, err := os.Getwd(); err == nil {
		o.CurrentWorkingDirectory = cwd
	}
}

// CreateDirectory creates path and any missing parents, private to the
// user and their group. It is a no-op when the directory already exists.
func (o *OperatingSystem) CreateDirectory(path string) error {
	return os.MkdirAll(path, 0o750)
}

func (o *OperatingSystem) setEnvironmentVariables() {
	for _, envVar := range os.Environ() {
		// Each entry takes the form "KEY=VALUE", e.g. USER=anonymous.
		key, value, _ := strings.Cut(envVar, "=")
		o.EnvironmentVariables = append(o.EnvironmentVariables, &EnvVar{
			Key:   key,
			Value: value,
		})
	}
}
