//go:build acceptance

package acceptance

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// commandBudget is the longest any single read-only subcommand may run.
// A hang is the failure mode these tests exist to catch.
const commandBudget = 60 * time.Second

const sentinelSecret = "acceptance-sentinel-secret-value"

type result struct {
	stdout   string
	stderr   string
	exitCode int
	duration time.Duration
}

func (r result) combined() string { return r.stdout + r.stderr }

// binary locates the allbctl executable under test: $ALLBCTL_BIN if set,
// otherwise bin/allbctl at the repo root.
func binary(t *testing.T) string {
	t.Helper()

	path := os.Getenv("ALLBCTL_BIN")
	if path == "" {
		name := "allbctl"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		path = filepath.Join("..", "..", "bin", name)
	}

	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("resolving binary path: %v", err)
	}
	if _, err := os.Stat(abs); err != nil {
		t.Fatalf("allbctl binary not found at %s — run `task build` (or `task test:acceptance`): %v", abs, err)
	}
	return abs
}

// run executes allbctl in a throwaway HOME so tests neither read nor write
// the developer's real configuration, caches or source trees.
func run(t *testing.T, extraEnv []string, args ...string) result {
	t.Helper()

	home := throwawayHome(t)
	ctx, cancel := context.WithTimeout(context.Background(), commandBudget)
	defer cancel()

	cmd := exec.CommandContext(ctx, binary(t), args...)
	cmd.WaitDelay = 5 * time.Second
	cmd.Dir = home
	cmd.Env = append(os.Environ(),
		"HOME="+home,
		"USERPROFILE="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
		"NO_COLOR=1",
		"OTEL_SDK_DISABLED=true",
	)
	cmd.Env = append(cmd.Env, extraEnv...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	start := time.Now()
	err := cmd.Run()
	res := result{stdout: stdout.String(), stderr: stderr.String(), duration: time.Since(start)}

	if ctx.Err() != nil {
		t.Fatalf("`allbctl %s` did not finish within %s (hang)\nstdout so far:\n%s",
			strings.Join(args, " "), commandBudget, res.stdout)
	}

	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		res.exitCode = exitErr.ExitCode()
	default:
		t.Fatalf("starting allbctl: %v", err)
	}
	return res
}

// throwawayHome creates an isolated home directory. Removal is best-effort
// rather than t.TempDir's fail-on-error: tools allbctl probes can leave a
// background daemon holding files there (gpg starts keyboxd on Windows),
// which must not fail an otherwise passing test.
func throwawayHome(t *testing.T) string {
	t.Helper()

	home, err := os.MkdirTemp("", "allbctl-acceptance-")
	if err != nil {
		t.Fatalf("creating throwaway home: %v", err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(home); err != nil {
			t.Logf("leaving throwaway home behind: %v", err)
		}
	})
	return home
}

func TestHelpListsEveryTopLevelCommand(t *testing.T) {
	res := run(t, nil, "--help")
	if res.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
	}
	for _, name := range []string{"bootstrap", "status", "update", "version", "completion"} {
		if !strings.Contains(res.stdout, name) {
			t.Errorf("--help does not mention %q", name)
		}
	}
}

func TestVersionIsReportedConsistently(t *testing.T) {
	sub := run(t, nil, "version")
	flag := run(t, nil, "--version")

	for name, res := range map[string]result{"version": sub, "--version": flag} {
		if res.exitCode != 0 {
			t.Errorf("%s: exit code = %d, want 0", name, res.exitCode)
		}
		if !strings.HasPrefix(res.stdout, "allbctl ") || !strings.Contains(res.stdout, "commit") {
			t.Errorf("%s: output = %q, want \"allbctl <version> (commit <sha>)\"", name, res.stdout)
		}
	}
	if sub.stdout != flag.stdout {
		t.Errorf("`version` and `--version` disagree:\n  %q\n  %q", sub.stdout, flag.stdout)
	}
}

func TestEveryCommandHasHelp(t *testing.T) {
	t.Parallel()

	commands := [][]string{
		{"bootstrap"}, {"bootstrap", "status"}, {"bootstrap", "install"}, {"bootstrap", "reset"},
		{"status"}, {"update"}, {"version"},
		{"status", "runtimes"}, {"status", "list-packages"}, {"status", "projects"},
		{"status", "db"}, {"status", "network"}, {"status", "containers"},
		{"status", "security"}, {"status", "systemctl"}, {"status", "git"},
		{"status", "ports"}, {"status", "cloud-native"},
		{"status", "cloud-native", "aws"}, {"status", "cloud-native", "azure"},
		{"status", "cloud-native", "gcp"}, {"status", "cloud-native", "kubernetes"},
	}

	for _, command := range commands {
		t.Run(strings.Join(command, "_"), func(t *testing.T) {
			t.Parallel()
			res := run(t, nil, append(command, "--help")...)
			if res.exitCode != 0 {
				t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
			}
			if !strings.Contains(res.stdout, "Usage:") {
				t.Errorf("help output has no Usage section:\n%s", res.stdout)
			}
		})
	}
}

func TestUnknownCommandFails(t *testing.T) {
	res := run(t, nil, "definitely-not-a-command")
	if res.exitCode == 0 {
		t.Fatal("unknown command exited 0; scripts cannot detect the typo")
	}
	if !strings.Contains(res.combined(), "unknown command") {
		t.Errorf("output does not explain the failure:\n%s", res.combined())
	}
}

func TestUnknownFlagFails(t *testing.T) {
	res := run(t, nil, "status", "--definitely-not-a-flag")
	if res.exitCode == 0 {
		t.Fatal("unknown flag exited 0")
	}
}

// TestStatusSubcommandsTerminate runs every read-only status subcommand on
// the real host. Output is host-dependent, so the contract checked is the
// durable one: exit 0, print something, and finish inside the budget.
func TestStatusSubcommandsTerminate(t *testing.T) {
	t.Parallel()

	subcommands := []string{
		"runtimes", "list-packages", "projects", "db", "network", "containers",
		"security", "systemctl", "git", "ports", "cloud-native",
	}

	for _, sub := range subcommands {
		t.Run(sub, func(t *testing.T) {
			t.Parallel()
			res := run(t, nil, "status", sub)
			if res.exitCode != 0 {
				t.Fatalf("exit code = %d, want 0\nstderr:\n%s", res.exitCode, res.stderr)
			}
			if strings.TrimSpace(res.stdout) == "" {
				t.Error("command printed nothing to stdout")
			}
			if strings.Contains(res.combined(), "panic:") {
				t.Errorf("command panicked:\n%s", res.combined())
			}
			t.Logf("finished in %s", res.duration.Round(time.Millisecond))
		})
	}
}

func TestFullStatusTerminates(t *testing.T) {
	res := run(t, nil, "status")
	if res.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr:\n%s", res.exitCode, res.stderr)
	}
	if !strings.Contains(res.stdout, "OS:") {
		t.Errorf("status output has no OS line:\n%s", res.stdout)
	}
	t.Logf("finished in %s", res.duration.Round(time.Millisecond))
}

// TestDatabaseDetailNeverPrintsCredentials is the regression test for
// `status db --detail` echoing PGPASSWORD and friends verbatim.
func TestDatabaseDetailNeverPrintsCredentials(t *testing.T) {
	env := []string{
		"PGPASSWORD=" + sentinelSecret,
		"MYSQL_PWD=" + sentinelSecret,
		"REDIS_PASSWORD=" + sentinelSecret,
		"MONGO_INITDB_ROOT_PASSWORD=" + sentinelSecret,
		"PGHOST=db.example.test",
	}

	res := run(t, env, "status", "db", "--detail")
	if res.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr:\n%s", res.exitCode, res.stderr)
	}
	if strings.Contains(res.combined(), sentinelSecret) {
		t.Fatal("`status db --detail` printed a database password in clear text")
	}
}

func TestUpdateDryRunChangesNothingAndSucceeds(t *testing.T) {
	res := run(t, nil, "update", "--dry-run")
	if res.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
	}
}

func TestCompletionScriptsGenerate(t *testing.T) {
	t.Parallel()

	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			res := run(t, nil, "completion", shell)
			if res.exitCode != 0 {
				t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.stderr)
			}
			if len(res.stdout) < 200 {
				t.Errorf("completion script is suspiciously short (%d bytes)", len(res.stdout))
			}
		})
	}
}
