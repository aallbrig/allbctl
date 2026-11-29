//go:build acceptance

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A read-only command must not leave anything running. Tools such as gpg
// start a daemon (gpg-agent, keyboxd, dirmngr) the first time they are
// asked something, and a daemon started against a throwaway HOME outlives
// the test by hours. The suite guards against that in three ways:
//
//   - every throwaway HOME lives under one directory, suiteRoot, and
//     TestMain fails the run when a process whose arguments mention that
//     directory is still running after the last test;
//   - run pins GNUPGHOME inside the throwaway HOME and clears
//     SSH_AUTH_SOCK, so the developer's keyring and agent are out of reach
//     and the real gpg is never run;
//   - the test that does exercise the key-listing path puts a fake gpg and
//     ssh-add on PATH: this test binary, started under another name.

// suiteRoot holds every throwaway HOME of this run.
var suiteRoot string

// fakeToolLogEnv, when set, makes this test binary act as the tool it was
// started as (see fakeTool) and names the file its command line is
// appended to.
const fakeToolLogEnv = "ALLBCTL_ACCEPTANCE_FAKE_TOOL_LOG"

// What the fake tools print: one SSH identity and one GPG public key.
const (
	fakeSSHAddOutput = "256 SHA256:EXAMPLEexampleEXAMPLEexampleEXAMPLEexample0 dev@example.test (ED25519)\n"
	fakeGPGOutput    = "pub   rsa4096/0A1B2C3D 2024-01-01 [SC]\n" +
		"uid         [ultimate] Dev Example <dev@example.test>\n"
)

// What the fake npm prints: two global packages, one of them outdated.
const (
	fakeNpmListOutput     = "/usr/local/lib\n├── left-pad@1.0.0\n└── semver@7.6.0\n"
	fakeNpmOutdatedOutput = `{"left-pad":{"current":"1.0.0","wanted":"1.3.0","latest":"1.3.0"}}` + "\n"
)

// lingerEnv, when set, makes this test binary do nothing for a minute: a
// stand-in for a daemon that was left running.
const lingerEnv = "ALLBCTL_ACCEPTANCE_LINGER"

func TestMain(m *testing.M) {
	if logFile := os.Getenv(fakeToolLogEnv); logFile != "" {
		os.Exit(fakeTool(logFile, os.Args, os.Stdout))
	}
	if os.Getenv(lingerEnv) != "" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(runSuite(m))
}

// runSuite runs the tests and then fails the run if any of them left a
// process behind.
func runSuite(m *testing.M) int {
	root, err := os.MkdirTemp("", "allbctl-acceptance-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "creating the directory for throwaway homes: %v\n", err)
		return 1
	}
	suiteRoot = root

	code := m.Run()

	leftovers, err := leftoverProcesses(root, 3*time.Second)
	switch {
	case err != nil:
		fmt.Fprintf(os.Stderr, "leftover-process check skipped: %v\n", err)
	case len(leftovers) > 0:
		fmt.Fprintf(os.Stderr, "FAIL: processes started against a throwaway HOME are still running:\n  %s\n",
			strings.Join(leftovers, "\n  "))
		code = 1
	}

	if err := os.RemoveAll(root); err != nil {
		fmt.Fprintf(os.Stderr, "leaving %s behind: %v\n", root, err)
	}
	return code
}

// fakeTool stands in for a tool allbctl runs (gpg, ssh-add, npm, the cloud
// CLIs): it records how it was called and prints a fixed answer. It never
// starts anything and never uses the network.
func fakeTool(logFile string, argv []string, stdout io.Writer) int {
	name := strings.TrimSuffix(filepath.Base(argv[0]), ".exe")
	line := strings.Join(append([]string{name}, argv[1:]...), " ") + "\n"

	log, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 3
	}
	_, writeErr := log.WriteString(line)
	if closeErr := log.Close(); writeErr != nil || closeErr != nil {
		return 3
	}

	answer, known := fakeToolAnswer(name, argv[1:])
	if !known {
		return 4
	}
	if _, err := io.WriteString(stdout, answer); err != nil {
		return 3
	}
	return 0
}

// fakeToolAnswer is what the fake tool called name prints for args, and
// whether there is such a fake.
func fakeToolAnswer(name string, args []string) (answer string, known bool) {
	switch name {
	case "gpg":
		return fakeGPGOutput, true
	case "ssh-add":
		return fakeSSHAddOutput, true
	case "npm":
		if len(args) > 0 && args[0] == "outdated" {
			return fakeNpmOutdatedOutput, true
		}
		return fakeNpmListOutput, true
	case "gcloud":
		return fakeGCloudVersionOutput, true
	case "az":
		return fakeAzureVersionOutput, true
	case "kubectl":
		return fakeKubectlOutput(args), true
	default:
		return "", false
	}
}

// fakeTools returns a directory holding this test binary under each of the
// given tool names, to be used as PATH.
func fakeTools(t *testing.T, names ...string) string {
	t.Helper()

	self, err := os.Executable()
	if err != nil {
		t.Fatalf("locating the test binary: %v", err)
	}
	content, err := os.ReadFile(self)
	if err != nil {
		t.Fatalf("reading the test binary: %v", err)
	}

	dir := t.TempDir()
	for _, name := range names {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o700); err != nil {
			t.Fatalf("installing fake %s: %v", name, err)
		}
	}
	return dir
}

// leftoverProcesses lists the running processes whose command line mentions
// root. A process caught while exiting is given until patience runs out.
// Windows has no ps; there the check is skipped.
func leftoverProcesses(root string, patience time.Duration) ([]string, error) {
	if runtime.GOOS == "windows" {
		return nil, nil
	}

	deadline := time.Now().Add(patience)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		out, err := exec.CommandContext(ctx, "ps", "-axww", "-o", "pid=,command=").Output()
		cancel()
		if err != nil {
			return nil, fmt.Errorf("listing processes with ps: %w", err)
		}

		found := processesReferencing(string(out), root)
		if len(found) == 0 || time.Now().After(deadline) {
			return found, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// processesReferencing returns the lines of `ps -o pid=,command=` output
// that mention needle.
func processesReferencing(psOutput, needle string) []string {
	var found []string
	for line := range strings.SplitSeq(psOutput, "\n") {
		if line = strings.TrimSpace(line); strings.Contains(line, needle) {
			found = append(found, line)
		}
	}
	return found
}

func TestProcessesReferencing(t *testing.T) {
	const root = "/tmp/allbctl-acceptance-123"
	psOutput := "    1 /sbin/init\n" +
		"  812 sshd: /usr/sbin/sshd -D\n" +
		" 4242 keyboxd --homedir " + root + "/home-1/.gnupg --daemon\n" +
		" 4243 gpg-agent --homedir /home/dev/.gnupg --daemon\n" +
		" 4250 /usr/bin/example --config=" + root + "/home-2/.config/example.toml\n"

	got := processesReferencing(psOutput, root)
	want := []string{
		"4242 keyboxd --homedir " + root + "/home-1/.gnupg --daemon",
		"4250 /usr/bin/example --config=" + root + "/home-2/.config/example.toml",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("processesReferencing() = %q, want %q", got, want)
	}
	if got := processesReferencing(psOutput, "/tmp/allbctl-acceptance-999"); len(got) != 0 {
		t.Errorf("processesReferencing() = %q for a directory nothing mentions", got)
	}
}

// The leftover check has to be able to see a process that is still
// running; otherwise it would pass no matter what.
func TestLeftoverProcessesSeesARunningProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the leftover-process check needs ps")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("locating the test binary: %v", err)
	}

	// The stand-in daemon is this test binary, given the directory as an
	// argument the way `keyboxd --homedir <dir>` is.
	marker := filepath.Join(t.TempDir(), "still-running")
	lingerer := exec.CommandContext(t.Context(), self, "--homedir", marker)
	lingerer.Env = append(os.Environ(), lingerEnv+"=1")
	if startErr := lingerer.Start(); startErr != nil {
		t.Fatalf("starting a process to find: %v", startErr)
	}
	t.Cleanup(func() {
		if killErr := lingerer.Process.Kill(); killErr != nil {
			t.Logf("stopping the stand-in daemon: %v", killErr)
		}
		// Wait reports the kill as an error; reaping is all that matters.
		if waitErr := lingerer.Wait(); waitErr == nil {
			t.Log("the stand-in daemon exited on its own")
		}
	})

	found, err := leftoverProcesses(marker, 0)
	if err != nil {
		t.Skipf("cannot list processes here: %v", err)
	}
	if len(found) == 0 {
		t.Errorf("leftoverProcesses() did not see the running process mentioning %s", marker)
	}
}

func TestThrowawayHomesLiveUnderTheSuiteRoot(t *testing.T) {
	home := throwawayHome(t)
	if suiteRoot == "" || !strings.HasPrefix(home, suiteRoot+string(filepath.Separator)) {
		t.Errorf("throwawayHome() = %s, want a directory under the suite root %q", home, suiteRoot)
	}
}

// keyringHome returns a throwaway HOME that has what makes `status
// security` ask its tools: a GnuPG public keyring and an SSH agent socket.
// It returns the environment that points allbctl at them and at the fake
// tools, and the file the fakes log to.
func keyringHome(t *testing.T) (home string, env []string, logFile string) {
	t.Helper()

	home = throwawayHome(t)
	gnupg := filepath.Join(home, ".gnupg")
	if err := os.MkdirAll(gnupg, 0o700); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(home, "agent.sock")
	for _, file := range []string{filepath.Join(gnupg, "pubring.kbx"), socket} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	logFile = filepath.Join(home, "fake-tools.log")
	env = []string{
		"PATH=" + fakeTools(t, "gpg", "ssh-add"),
		"GNUPGHOME=" + gnupg,
		"SSH_AUTH_SOCK=" + socket,
		fakeToolLogEnv + "=" + logFile,
	}
	return home, env, logFile
}

// TestSecurityListsKeysWithoutStartingDaemons drives the one path on which
// allbctl runs gpg — a keyring exists — against a fake gpg, and pins the
// flags that keep the real one from starting gpg-agent, keyboxd or dirmngr.
func TestSecurityListsKeysWithoutStartingDaemons(t *testing.T) {
	home, env, logFile := keyringHome(t)

	res := runIn(t, home, env, "status", "security")
	if res.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
	}
	for _, want := range []string{
		"    - 256 SHA256:EXAMPLEexampl... dev@example.test (ED25519)\n",
		"    - rsa4096/0A1B2C3D - Dev Example <dev@example.test>\n",
	} {
		if !strings.Contains(res.stdout, want) {
			t.Errorf("output does not list %q:\n%s", want, res.stdout)
		}
	}

	logged, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("the fake tools were not run: %v", err)
	}
	var gpgLine string
	for line := range strings.SplitSeq(string(logged), "\n") {
		if strings.HasPrefix(line, "gpg ") {
			gpgLine = line
		}
	}
	for _, flag := range []string{"--no-autostart", "--batch", "--no-tty", "--no-auto-check-trustdb", "--list-keys"} {
		if !strings.Contains(" "+gpgLine+" ", " "+flag+" ") {
			t.Errorf("gpg was run as %q, want %s in it", gpgLine, flag)
		}
	}
	if !strings.Contains(string(logged), "ssh-add -l\n") {
		t.Errorf("ssh-add was not asked for its identities; the fakes logged:\n%s", logged)
	}
}

func TestSecurityJSONReportsTheProbeStatus(t *testing.T) {
	type tool struct {
		Status string            `json:"status"`
		Keys   []json.RawMessage `json:"keys"`
	}
	type document struct {
		Data struct {
			SSHAgent tool `json:"sshAgent"`
			GPG      tool `json:"gpg"`
		} `json:"data"`
	}
	decode := func(res result) document {
		t.Helper()
		if res.exitCode != 0 {
			t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
		}
		var doc document
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("stdout is not JSON: %v\n%s", err, res.stdout)
		}
		return doc
	}

	home, env, _ := keyringHome(t)
	asked := decode(runIn(t, home, env, "status", "security", "--output", "json"))
	if asked.Data.GPG.Status != "ok" || len(asked.Data.GPG.Keys) != 1 {
		t.Errorf("gpg = %+v, want status ok and the fake's key", asked.Data.GPG)
	}
	if asked.Data.SSHAgent.Status != "ok" || len(asked.Data.SSHAgent.Keys) != 1 {
		t.Errorf("sshAgent = %+v, want status ok and the fake's identity", asked.Data.SSHAgent)
	}

	// Without a keyring gpg is not run at all, fake or real.
	bare := decode(run(t, nil, "status", "security", "--output", "json"))
	if status := bare.Data.GPG.Status; status != "notConfigured" && status != "notInstalled" {
		t.Errorf("gpg status = %q in a HOME without a keyring, want notConfigured or notInstalled", status)
	}
	missing := decode(run(t, withoutTools(t), "status", "security", "--output", "json"))
	if missing.Data.GPG.Status != "notInstalled" || missing.Data.SSHAgent.Status != "notInstalled" {
		t.Errorf("statuses = %q, %q without any tool, want notInstalled",
			missing.Data.SSHAgent.Status, missing.Data.GPG.Status)
	}
}
