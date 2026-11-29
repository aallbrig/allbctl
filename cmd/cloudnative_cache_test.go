package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// A shared configuration file as `aws configure sso` and a text editor
// leave it, with obviously fake account IDs.
const sampleAWSConfig = `# personal
[default]
region = us-east-1

[profile dev]
sso_session = corp
sso_account_id = 111111111111
sso_role_name = Developer

; a profile name with a space is quoted
[profile "data team"]
role_arn = arn:aws:iam::222222222222:role/Analyst
source_profile = dev

[sso-session corp]
sso_start_url = https://example.test/start
sso_region = us-east-1

[services local]
s3 =
  endpoint_url = http://localhost:4566

[profile dev]
region = eu-west-1

[not-a-profile]
region = us-west-2
`

// A shared credentials file; what its profiles hold does not matter here.
const sampleAWSKeyFile = `[default]
credential_process = /usr/local/bin/example-credential-helper default

[ci]
credential_process = /usr/local/bin/example-credential-helper ci
`

func TestAWSProfileNames(t *testing.T) {
	tests := []struct {
		name        string
		config      string
		credentials string
		want        []string
	}{
		{
			"profiles of the configuration first, then those only in the credentials file",
			sampleAWSConfig, sampleAWSKeyFile,
			[]string{"default", "dev", "data team", "ci"},
		},
		{"only a credentials file", "", sampleAWSKeyFile, []string{"default", "ci"}},
		{"only a configuration file", "[profile solo]\nregion = us-east-1\n", "", []string{"solo"}},
		{"Windows line endings", "[default]\r\nregion = us-east-1\r\n[profile dev]\r\n", "", []string{"default", "dev"}},
		{"neither file", "", "", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := awsProfileNames(tt.config, tt.credentials)
			if got == nil || !slices.Equal(got, tt.want) {
				t.Errorf("awsProfileNames() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestReadAWSProfiles_ReadsTheFilesTheCLIWouldRead(t *testing.T) {
	home := t.TempDir()
	env := map[string]string{}
	files := awsFiles{home: home, getenv: func(key string) string { return env[key] }}

	if got := readAWSProfiles(files); len(got) != 0 {
		t.Errorf("without any file: %v, want no profiles", got)
	}

	writeTestFile(t, filepath.Join(home, ".aws", "config"), sampleAWSConfig)
	writeTestFile(t, filepath.Join(home, ".aws", "credentials"), sampleAWSKeyFile)
	if got, want := readAWSProfiles(files), []string{"default", "dev", "data team", "ci"}; !slices.Equal(got, want) {
		t.Errorf("readAWSProfiles() = %v, want %v", got, want)
	}

	// Both files can be moved with the CLI's own variables.
	elsewhere := filepath.Join(home, "elsewhere")
	writeTestFile(t, filepath.Join(elsewhere, "config"), "[profile moved]\n")
	writeTestFile(t, filepath.Join(elsewhere, "credentials"), "[moved-credentials]\n")
	env["AWS_CONFIG_FILE"] = filepath.Join(elsewhere, "config")
	env["AWS_SHARED_CREDENTIALS_FILE"] = filepath.Join(elsewhere, "credentials")
	if got, want := readAWSProfiles(files), []string{"moved", "moved-credentials"}; !slices.Equal(got, want) {
		t.Errorf("readAWSProfiles() with the files moved = %v, want %v", got, want)
	}
}

func TestAWSCredentialState(t *testing.T) {
	home := t.TempDir()
	env := map[string]string{}
	files := awsFiles{home: home, getenv: func(key string) string { return env[key] }}
	writeTestFile(t, filepath.Join(home, ".aws", "config"), sampleAWSConfig)

	initial := files.credentialState()
	if files.credentialState() != initial {
		t.Error("the state changed without a change")
	}

	// Signing in writes a token to the single sign-on cache.
	writeTestFile(t, filepath.Join(home, ".aws", "sso", "cache", "session.json"), "{}")
	signedIn := files.credentialState()
	if signedIn == initial {
		t.Error("the state did not change when a single sign-on session was cached")
	}

	// The CLI's own cache of assumed-role credentials is written by the
	// very check that is being cached.
	writeTestFile(t, filepath.Join(home, ".aws", "cli", "cache", "role.json"), "{}")
	if files.credentialState() != signedIn {
		t.Error("the state follows ~/.aws/cli/cache, which the connectivity check itself writes")
	}

	const secret = "example-value-of-the-variable"
	env["AWS_SECRET_ACCESS_KEY"] = secret
	withEnv := files.credentialState()
	if withEnv == signedIn {
		t.Error("the state did not change when credentials appeared in the environment")
	}
	if strings.Contains(withEnv, secret) || strings.Contains(withEnv, home) {
		t.Errorf("the state %q carries a secret or a path", withEnv)
	}
	env["AWS_SECRET_ACCESS_KEY"] = "another-value-of-the-variable"
	if files.credentialState() != withEnv {
		t.Error("the state depends on the value of a secret, not just on its presence")
	}
}

func TestKubeConfigState_FollowsTheKubeconfig(t *testing.T) {
	home := t.TempDir()
	env := map[string]string{}
	getenv := func(key string) string { return env[key] }

	before := kubeConfigState(home, getenv)
	writeTestFile(t, filepath.Join(home, ".kube", "config"), "current-context: staging\n")
	inHome := kubeConfigState(home, getenv)
	if inHome == before {
		t.Error("the state did not change when ~/.kube/config appeared")
	}

	other := filepath.Join(home, "other-kubeconfig")
	writeTestFile(t, other, "current-context: production\n")
	env["KUBECONFIG"] = other + string(os.PathListSeparator) + filepath.Join(home, "missing")
	if kubeConfigState(home, getenv) == inHome {
		t.Error("the state does not follow $KUBECONFIG")
	}
}

// fakeCloudCLI installs a shell script as the only executable on PATH. It
// appends a line to a log every time it runs and exits with the status in
// the file next to it.
func fakeCloudCLI(t *testing.T, name string) (logFile, statusFile string) {
	t.Helper()
	if runtime.GOOS == goosWindows {
		t.Skip("the fake CLI is a shell script")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	logFile, statusFile = filepath.Join(dir, "calls.log"), filepath.Join(dir, "exit-status")
	writeTestFile(t, statusFile, "0")
	fakeExecutable(t, dir, name, "#!/bin/sh\n"+
		"echo \"$*\" >> '"+logFile+"'\n"+
		// What a real CLI prints here names the account: none of it may be kept.
		"echo '{\"Account\": \"111111111111\", \"Arn\": \"arn:aws:iam::111111111111:user/dev\"}'\n"+
		"exit \"$(cat '"+statusFile+"')\"\n")
	return logFile, statusFile
}

func TestConnected_RemembersOnlyWhetherTheCheckSucceeded(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	logFile, statusFile := fakeCloudCLI(t, "allbctl-fake-cloud")
	check := connectivityCheck{
		Kind:  answerKindAWSIdentity,
		Name:  "account-111111111111-admin",
		Bin:   "allbctl-fake-cloud",
		Args:  []string{"sts", "get-caller-identity", "--profile", "account-111111111111-admin"},
		State: "signed in",
		TTL:   awsIdentityTTL,
	}
	ask := func(want bool) {
		t.Helper()
		// A new run of allbctl each time.
		updateAnswers = answerCacheIn(dir, clock, false)
		if got := connected(t.Context(), check); got != want {
			t.Errorf("connected() = %v, want %v", got, want)
		}
	}

	ask(true)
	ask(true)
	clock.Advance(awsIdentityTTL - time.Minute)
	ask(true)
	if got := countLinesOf(t, logFile); got != 1 {
		t.Fatalf("the CLI was run %d times within %v, want once", got, awsIdentityTTL)
	}

	// Nothing the CLI printed, and no profile name, reaches the cache.
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("cache entries = %v, %v; want one", entries, err)
	}
	cached, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"111111111111", "arn:aws", "admin"} {
		if strings.Contains(string(cached), leaked) || strings.Contains(entries[0].Name(), leaked) {
			t.Errorf("the cache entry carries %q:\n%s", leaked, cached)
		}
	}

	// The credentials expire: after an hour the check is made again, and
	// its failure is remembered for a shorter while.
	writeTestFile(t, statusFile, "255")
	clock.Advance(2 * time.Minute)
	ask(false)
	ask(false)
	if got := countLinesOf(t, logFile); got != 2 {
		t.Fatalf("the CLI was run %d times, want 2", got)
	}
	clock.Advance(notConnectedTTL + time.Second)
	ask(false)
	if got := countLinesOf(t, logFile); got != 3 {
		t.Errorf("the CLI was run %d times after %v of being disconnected, want 3", got, notConnectedTTL)
	}

	// Signing in changes the fingerprint: asked at once.
	writeTestFile(t, statusFile, "0")
	check.State = "signed in again"
	ask(true)
	if got := countLinesOf(t, logFile); got != 4 {
		t.Errorf("the CLI was run %d times after signing in, want 4", got)
	}
}

func TestConnected_RefreshAsksAgain(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	logFile, _ := fakeCloudCLI(t, "allbctl-fake-cloud")
	check := connectivityCheck{
		Kind: answerKindClusterReachable, Name: cliKubectl, Bin: "allbctl-fake-cloud",
		Args: []string{"cluster-info"}, TTL: clusterReachableTTL,
	}

	for _, refresh := range []bool{false, false, true} {
		updateAnswers = answerCacheIn(dir, clock, refresh)
		if !connected(t.Context(), check) {
			t.Error("connected() = false, want true")
		}
	}
	if got := countLinesOf(t, logFile); got != 2 {
		t.Errorf("the CLI was run %d times, want 2: once, and once more with --refresh", got)
	}
}

func TestCacheDebugRecords_MaskAccountIDsInNames(t *testing.T) {
	query := answerQuery{Kind: answerKindAWSIdentity, Name: "account-111111111111-admin"}
	if got := query.logName(); strings.Contains(got, "111111111111") {
		t.Errorf("logName() = %q, shows the account ID", got)
	}
	if got := (answerQuery{Kind: answerKindToolOutput, Name: "combined go version"}).logName(); got != "combined go version" {
		t.Errorf("logName() = %q, changed a name without an account ID", got)
	}
}

func TestCachedVersionStdout_LeavesOutStandardError(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	t.Chdir(t.TempDir())
	logFile := fakeScriptOnPath(t, "allbctl-fake-kubectl", "echo '{\"kustomizeVersion\":\"v5.0.4\"}'; echo 'a warning' >&2\n")

	for range 2 {
		updateAnswers = answerCacheIn(dir, clock, false)
		out, err := cachedVersionStdout(t.Context(), "allbctl-fake-kubectl", cliVersionSubcommand, "--client", "-o", "json")
		if err != nil || parseKustomizeVersion(out) != "5.0.4" {
			t.Errorf("cachedVersionStdout() = %q, %v; want only the JSON on standard output", out, err)
		}
	}
	if got := countLinesOf(t, logFile); got != 1 {
		t.Errorf("the tool was run %d times in two runs, want once", got)
	}
}
