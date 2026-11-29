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
	return runIn(t, throwawayHome(t), extraEnv, args...)
}

// unreachableProxy is a proxy address nothing listens on.
const unreachableProxy = "http://127.0.0.1:1"

// runIn executes allbctl with home as its HOME. The key tools are kept away
// from the developer's own state: GNUPGHOME is pinned inside home (GnuPG
// would otherwise follow an inherited GNUPGHOME, or %APPDATA% on Windows)
// and there is no SSH agent socket, so neither gpg nor ssh-add has anything
// to ask unless a test provides it through extraEnv.
func runIn(t *testing.T, home string, extraEnv []string, args ...string) result {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), commandBudget)
	defer cancel()

	cmd := exec.CommandContext(ctx, binary(t), args...)
	cmd.WaitDelay = 5 * time.Second
	cmd.Dir = home
	cmd.Env = append(os.Environ(),
		"HOME="+home,
		"USERPROFILE="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
		"GNUPGHOME="+filepath.Join(home, ".gnupg"),
		"SSH_AUTH_SOCK=",
		"NO_COLOR=1",
		"OTEL_SDK_DISABLED=true",
		// No test reaches the internet over HTTP: every request allbctl
		// makes itself (release feeds, the public-address service) goes to
		// a proxy that does not exist, and fails at once.
		"HTTPS_PROXY="+unreachableProxy,
		"HTTP_PROXY="+unreachableProxy,
		"NO_PROXY=",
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

// throwawayHome creates an isolated home directory under suiteRoot, so
// that TestMain can tell whether anything started against one is still
// running once the suite is over. Removal is best-effort rather than
// t.TempDir's fail-on-error: a tool allbctl probes may still hold a file
// there on Windows, and that is reported by the leftover-process check
// rather than by whichever test happened to create the directory.
func throwawayHome(t *testing.T) string {
	t.Helper()

	home, err := os.MkdirTemp(suiteRoot, "home-")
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
	for _, name := range []string{"bootstrap", "schema", "status", "update", "version", "completion"} {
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

// TestErrorsAreReportedOnceOnStderr is the regression test for failures
// being printed twice: once by cobra on stderr and again on stdout.
func TestErrorsAreReportedOnceOnStderr(t *testing.T) {
	failures := map[string][]string{
		"unknown command": {"definitely-not-a-command"},
		"unknown flag":    {"status", "--definitely-not-a-flag"},
	}

	for message, args := range failures {
		t.Run(message, func(t *testing.T) {
			res := run(t, nil, args...)
			if res.exitCode == 0 {
				t.Fatal("exit code = 0, want non-zero")
			}
			if strings.Contains(res.stdout, message) {
				t.Errorf("the error was printed on stdout, where it corrupts piped output:\n%s", res.stdout)
			}
			if n := strings.Count(res.stderr, message); n != 1 {
				t.Errorf("the error appears %d times on stderr, want exactly once:\n%s", n, res.stderr)
			}
		})
	}
}

// TestConfigFileNoticeStaysOffStdout checks that loading a config file does
// not add a diagnostic line to a command's output.
func TestConfigFileNoticeStaysOffStdout(t *testing.T) {
	config := filepath.Join(t.TempDir(), "allbctl.yaml")
	if err := os.WriteFile(config, []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("writing config file: %v", err)
	}

	plain := run(t, nil, "version")
	res := run(t, nil, "--config", config, "version")
	if res.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
	}
	if res.stdout != plain.stdout {
		t.Errorf("stdout changed when a config file was loaded:\n  without: %q\n  with:    %q", plain.stdout, res.stdout)
	}
	if !strings.Contains(res.stderr, "Using config file:") {
		t.Errorf("stderr does not say which config file was used:\n%s", res.stderr)
	}
}

// The exit-code contract documented in `allbctl --help` and README.md.
const (
	exitFailure = 1
	exitUsage   = 2
)

// TestUsageErrorsExitTwo covers every way of getting the command line wrong:
// each must exit 2, explain itself once on stderr with the usage, attempt
// nothing and print nothing on stdout.
//
// Every `update` case passes --dry-run and no `bootstrap install` or
// `bootstrap reset` case exists, so a regression in argument validation can
// never turn one of these into a command that changes the machine.
func TestUsageErrorsExitTwo(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		args    []string
		message string
	}{
		{
			name:    "unknown --managers value",
			args:    []string{"update", "--dry-run", "--managers", "definitely-not-a-manager"},
			message: `"definitely-not-a-manager" cannot be updated by allbctl`,
		},
		{
			name:    "--managers value allbctl refuses to update",
			args:    []string{"update", "--dry-run", "--managers", "npm,pip"},
			message: `"pip" cannot be updated by allbctl`,
		},
		{
			name:    "empty --managers",
			args:    []string{"update", "--dry-run", "--managers="},
			message: "--managers needs at least one package manager name",
		},
		{
			name:    "extra argument to update",
			args:    []string{"update", "--dry-run", "extra"},
			message: `"allbctl update" takes no arguments, got "extra"`,
		},
		{
			name:    "extra argument to version",
			args:    []string{"version", "extra"},
			message: `"allbctl version" takes no arguments, got "extra"`,
		},
		{
			name:    "extra argument to bootstrap status",
			args:    []string{"bootstrap", "status", "extra"},
			message: `"allbctl bootstrap status" takes no arguments, got "extra"`,
		},
		{
			name:    "extra argument to a status subcommand",
			args:    []string{"status", "runtimes", "extra"},
			message: `"allbctl status runtimes" takes no arguments, got "extra"`,
		},
		{
			name:    "too many arguments to status db",
			args:    []string{"status", "db", "sqlite3", "postgres"},
			message: "takes at most one argument",
		},
		{
			name:    "mistyped status subcommand",
			args:    []string{"status", "definitely-not-a-subcommand"},
			message: `unknown command "definitely-not-a-subcommand" for "allbctl status"`,
		},
		{
			name:    "mistyped bootstrap subcommand",
			args:    []string{"bootstrap", "definitely-not-a-subcommand"},
			message: `unknown command "definitely-not-a-subcommand" for "allbctl bootstrap"`,
		},
		{
			name:    "help for an unknown command",
			args:    []string{"help", "definitely-not-a-command"},
			message: `unknown help topic "definitely-not-a-command"`,
		},
		{
			name:    "help for an unknown subcommand",
			args:    []string{"help", "status", "definitely-not-a-subcommand"},
			message: `unknown help topic "status definitely-not-a-subcommand"`,
		},
		{
			name:    "completion for an unknown shell",
			args:    []string{"completion", "definitely-not-a-shell"},
			message: `unknown command "definitely-not-a-shell" for "allbctl completion"`,
		},
		{
			name:    "extra argument to a completion script",
			args:    []string{"completion", "bash", "extra"},
			message: `"allbctl completion bash" takes no arguments, got "extra"`,
		},
		{
			name:    "unknown flag to a completion script",
			args:    []string{"completion", "zsh", "--definitely-not-a-flag"},
			message: "unknown flag: --definitely-not-a-flag",
		},
		{
			name:    "conflicting --dirty and --clean",
			args:    []string{"status", "projects", "--dirty", "--clean"},
			message: "--clean and --dirty cannot be used together",
		},
		{
			name:    "negative --limit",
			args:    []string{"status", "projects", "--limit", "-1"},
			message: "invalid --limit -1",
		},
		{
			name:    "non-numeric --limit",
			args:    []string{"status", "projects", "--limit", "many"},
			message: `invalid argument "many" for "--limit" flag`,
		},
		{
			name:    "unknown package manager",
			args:    []string{"status", "list-packages", "definitely-not-a-manager"},
			message: `unknown package manager "definitely-not-a-manager"`,
		},
		{
			name:    "unknown database",
			args:    []string{"status", "db", "definitely-not-a-database"},
			message: `unknown database "definitely-not-a-database"`,
		},
		{
			name:    "--config file that does not exist",
			args:    []string{"--config", filepath.Join(t.TempDir(), "missing.yaml"), "version"},
			message: "invalid --config",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res := run(t, nil, tc.args...)

			if res.exitCode != exitUsage {
				t.Errorf("exit code = %d, want %d (usage error)\nstderr:\n%s", res.exitCode, exitUsage, res.stderr)
			}
			if n := strings.Count(res.stderr, tc.message); n != 1 {
				t.Errorf("%q appears %d time(s) on stderr, want exactly once:\n%s", tc.message, n, res.stderr)
			}
			if !strings.Contains(res.stderr, "Usage:") {
				t.Errorf("a usage error must be followed by the usage:\n%s", res.stderr)
			}
			if res.stdout != "" {
				t.Errorf("a usage error printed to stdout, where it corrupts piped output:\n%s", res.stdout)
			}
		})
	}
}

// TestRuntimeFailureGoesToStderrWithoutUsage uses `bootstrap status`, a
// read-only check that cannot pass in an empty throwaway HOME, as a command
// that runs and fails.
func TestRuntimeFailureGoesToStderrWithoutUsage(t *testing.T) {
	const failure = "machine is not fully configured"

	res := run(t, nil, "bootstrap", "status")

	if res.exitCode != exitFailure {
		t.Fatalf("exit code = %d, want %d: the check must fail on an unconfigured machine\n%s",
			res.exitCode, exitFailure, res.combined())
	}
	if !strings.Contains(res.stdout, "Workstation Bootstrap Status:") {
		t.Errorf("the report (data) is missing from stdout:\n%s", res.stdout)
	}
	if strings.Contains(res.stdout, failure) {
		t.Errorf("the error was printed on stdout:\n%s", res.stdout)
	}
	if n := strings.Count(res.stderr, failure); n != 1 {
		t.Errorf("the error appears %d time(s) on stderr, want exactly once:\n%s", n, res.stderr)
	}
	if strings.Contains(res.combined(), "Usage:") {
		t.Errorf("usage was dumped for a runtime failure:\n%s", res.combined())
	}
}

func TestSuccessLeavesStderrEmpty(t *testing.T) {
	res := run(t, nil, "version")
	if res.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
	}
	if res.stderr != "" {
		t.Errorf("a successful command wrote to stderr:\n%s", res.stderr)
	}
}

// A supported manager that is not installed is skipped, not an error, so one
// --managers list can be shared between machines.
func TestUpdateDryRunSkipsManagersThatAreNotInstalled(t *testing.T) {
	// No machine has all three: apt is Linux-only, brew macOS-only and
	// winget Windows-only.
	res := run(t, nil, "update", "--dry-run", "--managers", "apt,brew,winget")
	if res.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
	}
	if !strings.Contains(res.stdout, "not detected on this system") {
		t.Errorf("output does not say which managers were skipped:\n%s", res.stdout)
	}
	if res.stderr != "" {
		t.Errorf("a successful dry run wrote to stderr:\n%s", res.stderr)
	}
}

func TestHelpDocumentsTheExitCodes(t *testing.T) {
	res := run(t, nil, "--help")
	for _, want := range []string{"Exit codes:", "130"} {
		if !strings.Contains(res.stdout, want) {
			t.Errorf("--help does not document the exit codes (missing %q)", want)
		}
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

// withoutTools is an environment in which no external tool can be found:
// PATH holds one empty directory.
func withoutTools(t *testing.T) []string {
	t.Helper()
	return []string{"PATH=" + t.TempDir()}
}

// systemctlNotice is what `status systemctl` says where systemd cannot be
// queried: it does not exist on macOS and Windows, and is absent from PATH
// in the withoutTools environment on Linux.
func systemctlNotice() string {
	switch runtime.GOOS {
	case "darwin":
		return "systemctl: not available on macOS"
	case "windows":
		return "systemctl: not available on Windows"
	default:
		return "systemctl: not installed"
	}
}

// TestMissingToolIsANoticeNotAFailure: asking about a tool that is absent is
// answered with one line on stdout, worded the same way by every command,
// and exit code 0. It is status information, not a failure.
func TestMissingToolIsANoticeNotAFailure(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		args []string
		want string
	}{
		{name: "git", args: []string{"status", "git"}, want: "git: not installed"},
		{name: "systemctl", args: []string{"status", "systemctl"}, want: systemctlNotice()},
		{name: "aws", args: []string{"status", "cloud-native", "aws"}, want: "aws: not installed"},
		{
			name: "every cloud CLI", args: []string{"status", "cloud-native"},
			want: "cloud CLIs (aws, gcloud, az, kubectl): not installed",
		},
		// The throwaway HOME has no ~/src.
		{name: "projects", args: []string{"status", "projects"}, want: "~/src: no such directory"},
		{name: "projects --all", args: []string{"status", "projects", "--all"}, want: "~/src: no such directory"},
		{name: "projects --dirty", args: []string{"status", "projects", "--dirty"}, want: "~/src: no such directory"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res := run(t, withoutTools(t), tc.args...)

			if res.exitCode != 0 {
				t.Errorf("exit code = %d, want 0\nstderr:\n%s", res.exitCode, res.stderr)
			}
			if got := strings.ReplaceAll(res.stdout, "\r\n", "\n"); got != tc.want+"\n" {
				t.Errorf("stdout = %q, want the one-line notice %q", res.stdout, tc.want)
			}
			if res.stderr != "" {
				t.Errorf("a notice is not an error, but stderr has:\n%s", res.stderr)
			}
		})
	}
}

// TestInvalidAWSRegionIsAUsageError: a --region that cannot be a region name
// is rejected before the AWS CLI or API is involved. It runs without any
// tool on PATH, so that even a regression here could not reach a real
// account.
func TestInvalidAWSRegionIsAUsageError(t *testing.T) {
	t.Parallel()

	for _, region := range []string{"useast1", "us-east-1a", "US-EAST-1", "us-east-1,us-west-2", ""} {
		t.Run(region, func(t *testing.T) {
			t.Parallel()
			res := run(t, withoutTools(t), "status", "cloud-native", "aws", "--region="+region)

			if region == "" {
				// An empty value means "every region", like no flag at all.
				if res.exitCode != 0 {
					t.Errorf("exit code = %d, want 0\nstderr:\n%s", res.exitCode, res.stderr)
				}
				return
			}
			if res.exitCode != exitUsage {
				t.Errorf("exit code = %d, want %d (usage error)\nstderr:\n%s", res.exitCode, exitUsage, res.stderr)
			}
			if want := "invalid --region"; strings.Count(res.stderr, want) != 1 || !strings.Contains(res.stderr, "Usage:") {
				t.Errorf("stderr should report %q once, with the usage:\n%s", want, res.stderr)
			}
			if res.stdout != "" {
				t.Errorf("a usage error printed to stdout:\n%s", res.stdout)
			}
		})
	}
}

// TestStatusSubcommandsWithoutAnyTool runs every status subcommand where
// none of the tools it would query exists. None may fail, and none may
// leave the user looking at empty output.
func TestStatusSubcommandsWithoutAnyTool(t *testing.T) {
	t.Parallel()

	subcommands := [][]string{
		{"runtimes"}, {"list-packages"}, {"projects"}, {"db"}, {"network"}, {"containers"},
		{"security"}, {"systemctl"}, {"git"}, {"ports"}, {"cloud-native"}, {"cloud-native", "aws"},
	}

	for _, sub := range subcommands {
		t.Run(strings.Join(sub, " "), func(t *testing.T) {
			t.Parallel()
			res := run(t, withoutTools(t), append([]string{"status"}, sub...)...)
			if res.exitCode != 0 {
				t.Errorf("exit code = %d, want 0\nstderr:\n%s", res.exitCode, res.stderr)
			}
			if strings.TrimSpace(res.stdout) == "" {
				t.Error("command printed nothing to stdout")
			}
			if strings.Contains(res.combined(), "panic:") {
				t.Errorf("command panicked:\n%s", res.combined())
			}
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

// TestHelpCommandMatchesHelpFlag: `allbctl help <command>` is the same help
// as `allbctl <command> --help`, on stdout, exit 0.
func TestHelpCommandMatchesHelpFlag(t *testing.T) {
	t.Parallel()

	for _, command := range [][]string{{"status"}, {"status", "projects"}, {"completion", "bash"}, {"update"}} {
		t.Run(strings.Join(command, " "), func(t *testing.T) {
			t.Parallel()
			viaCommand := run(t, nil, append([]string{"help"}, command...)...)
			viaFlag := run(t, nil, append(command, "--help")...)
			if viaCommand.exitCode != 0 {
				t.Fatalf("exit code = %d, want 0\n%s", viaCommand.exitCode, viaCommand.stderr)
			}
			if viaCommand.stdout == "" || viaCommand.stdout != viaFlag.stdout {
				t.Errorf("`help %[1]s` and `%[1]s --help` differ:\n%[2]s\n---\n%[3]s",
					strings.Join(command, " "), viaCommand.stdout, viaFlag.stdout)
			}
		})
	}
}

// TestBareCompletionListsShells: `allbctl completion` without a shell is a
// request for its help, not an error.
func TestBareCompletionListsShells(t *testing.T) {
	res := run(t, nil, "completion")
	if res.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.stderr)
	}
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		if !strings.Contains(res.stdout, shell) {
			t.Errorf("`completion` does not list %s:\n%s", shell, res.stdout)
		}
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

// TestRefreshBypassesTheUpdateCache drives the update cache end to end with
// a fake npm: the outdated count is asked for once, served from the cache
// directory on the next run, and asked for again with --refresh.
func TestRefreshBypassesTheUpdateCache(t *testing.T) {
	home := throwawayHome(t)
	logFile := filepath.Join(home, "fake-tools.log")
	env := []string{
		"PATH=" + fakeTools(t, "npm"),
		fakeToolLogEnv + "=" + logFile,
	}
	outdatedChecks := func() int {
		t.Helper()
		logged, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatalf("the fake npm was not run: %v", err)
		}
		return strings.Count(string(logged), "npm outdated ")
	}
	report := func(args ...string) {
		t.Helper()
		res := runIn(t, home, env, append([]string{"status", "list-packages", "npm", "--output", "json"}, args...)...)
		if res.exitCode != 0 {
			t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
		}
		if !strings.Contains(res.stdout, `"updatesAvailable": 1`) {
			t.Errorf("the document does not report the one outdated package:\n%s", res.stdout)
		}
	}

	report()
	if got := outdatedChecks(); got != 1 {
		t.Fatalf("first run asked npm for outdated packages %d times, want once", got)
	}

	cacheDir := filepath.Join(home, ".cache", "allbctl", "updates")
	entries, err := os.ReadDir(cacheDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("no cached answer under $XDG_CACHE_HOME (%s): %v", cacheDir, err)
	}

	report()
	if got := outdatedChecks(); got != 1 {
		t.Errorf("second run asked npm again (%d checks so far); want the cached answer", got)
	}

	report("--refresh")
	if got := outdatedChecks(); got != 2 {
		t.Errorf("--refresh left npm asked %d times, want 2", got)
	}
}

// TestCorruptUpdateCacheIsIgnored: a damaged cache file costs one fresh
// check, never the command.
func TestCorruptUpdateCacheIsIgnored(t *testing.T) {
	home := throwawayHome(t)
	env := []string{
		"PATH=" + fakeTools(t, "npm"),
		fakeToolLogEnv + "=" + filepath.Join(home, "fake-tools.log"),
	}
	args := []string{"status", "list-packages", "npm", "--output", "json"}

	if res := runIn(t, home, env, args...); res.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
	}
	cacheDir := filepath.Join(home, ".cache", "allbctl", "updates")
	entries, err := os.ReadDir(cacheDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("no cached answer under %s: %v", cacheDir, err)
	}
	for _, entry := range entries {
		if err := os.WriteFile(filepath.Join(cacheDir, entry.Name()), []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	res := runIn(t, home, env, args...)
	if res.exitCode != 0 || res.stderr != "" {
		t.Fatalf("with a corrupt cache: exit code = %d, stderr = %q; want 0 and nothing", res.exitCode, res.stderr)
	}
	if !strings.Contains(res.stdout, `"updatesAvailable": 1`) {
		t.Errorf("the document does not report the one outdated package:\n%s", res.stdout)
	}
}
