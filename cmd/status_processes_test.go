package cmd

import (
	"context"
	"io"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// `allbctl status` asks the machine by starting other programs, and how many
// it starts decides how long it takes: one run used to start some 440 of
// them. The tests below run the real sections against a machine made of
// fake tools (one shell script under many names, nothing else on PATH, a
// HOME of their own, release feeds served locally) and count the child
// processes, so that a regression in their number fails here rather than
// showing up as a slow command.

// fakeToolScript answers as whatever tool it was started as. Every answer
// is fixed; nothing is read but the script's own arguments.
const fakeToolScript = `#!/bin/sh
name=${0##*/}
case "$name $*" in
"git -C "*" status --porcelain=v2 --branch"*)
	printf '# branch.oid 1111111111111111111111111111111111111111\n# branch.head main\n# branch.upstream origin/main\n# branch.ab +0 -0\n' ;;
"git -C "*" remote get-url origin") echo "https://example.test/dev/${2##*/}.git" ;;
"git "*) exit 1 ;;
"gh api graphql "*)
	run='{"name":"build","conclusion":"SUCCESS","detailsUrl":"https://example.test/runs/private-run-id"}'
	checks="{\"ref\":{\"target\":{\"checkSuites\":{\"nodes\":[{\"checkRuns\":{\"nodes\":[$run]}}]}}}}"
	echo "{\"data\":{\"r0\":$checks,\"r1\":$checks,\"r2\":$checks,\"r3\":$checks}}" ;;
"gh api "*) echo '[{"name":"build","conclusion":"success","details_url":"https://example.test/runs/private-run-id"}]' ;;
"aws sts "*) echo '{"Account": "222222222222", "Arn": "arn:aws:sts::222222222222:assumed-role/Admin/dev"}' ;;
"npm list "*) printf '/usr/local/lib\n+-- left-pad@1.0.0\n` + "`" + `-- semver@7.6.0\n' ;;
"npm outdated "*) echo '{}' ;;
"pip3 list --outdated"*) echo '[]' ;;
"pip3 list "*) printf 'Package Version\n------- -------\npip 24.0\n' ;;
"brew outdated"*) ;;
"brew leaves") printf 'jq\nripgrep\n' ;;
"brew list --cask") echo example-cask ;;
"cargo install --list") printf 'ripgrep v14.1.0:\n    rg\n' ;;
"kubectl config get-contexts"*) echo staging ;;
"kubectl version --client -o json") echo '{"kustomizeVersion":"v5.0.4"}' ;;
"kubectl version --client") echo 'Client Version: v1.30.0' ;;
"go version") echo 'go version go1.99.0 linux/amd64' ;;
"go env GOPATH") echo /nonexistent/gopath ;;
*) echo "$name 1.2.3" ;;
esac
`

// fakeToolNames are the names fakeToolScript is installed under: a
// developer machine's worth of runtimes, package managers, cloud CLIs,
// databases and AI agents.
var fakeToolNames = []string{
	"git", "gh",
	"python3", "node", "go", "ruby", "rustc", "java",
	"npm", "pip3", "cargo", "gem", "brew", "pyenv",
	"aws", "kubectl",
	"sqlite3", "psql", "postgres",
	"copilot", "claude", "ollama",
}

// fakeRepositories is how many repositories the fake machine has in ~/src.
const fakeRepositories = 4

// fakeDeveloperMachine makes the fake tools the only programs on PATH and
// gives the test a HOME with repositories, an AWS profile and a kubeconfig.
// It returns the update cache's directory.
func fakeDeveloperMachine(t *testing.T) (cacheDir string) {
	t.Helper()
	if runtime.GOOS == goosWindows {
		t.Skip("the fake tools are a shell script")
	}

	bin := t.TempDir()
	for _, name := range fakeToolNames {
		fakeExecutable(t, bin, name, fakeToolScript)
	}
	t.Setenv("PATH", bin)

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	for _, name := range []string{"AWS_PROFILE", "AWS_CONFIG_FILE", "AWS_SHARED_CREDENTIALS_FILE", "KUBECONFIG", "KUBECACHEDIR", "GOPATH"} {
		t.Setenv(name, "")
	}
	for i := range fakeRepositories {
		mustMkdirAll(t, filepath.Join(home, "src", "repo-"+string(rune('a'+i)), ".git"))
	}
	writeTestFile(t, filepath.Join(home, ".aws", "config"), "[default]\nregion = us-east-1\n")
	writeTestFile(t, filepath.Join(home, ".kube", "config"), "current-context: staging\n")
	// One Ollama model, and a server that listens.
	writeTestFile(t, filepath.Join(home, ".ollama", "models", "manifests", "registry.example.test", "library", "llama3.2", "latest"), "{}")
	t.Setenv("OLLAMA_MODELS", "")
	t.Setenv("OLLAMA_HOST", localListener(t))
	t.Chdir(home)

	newFeedServer(t)
	localConnectivityProbe(t)
	newPublicIPStub(t, "203.0.113.7")
	return useUpdateAnswers(t, newTestClock())
}

// statusRun is what one run of the status sections did.
type statusRun struct {
	// sections holds the text of every section, by name.
	sections map[string]string
	// commands lists the command line of every child process.
	commands []string
}

// runStatusSections gathers every section of `allbctl status` the way the
// command does and records the child processes it started.
func runStatusSections(t *testing.T) statusRun {
	t.Helper()
	var mu sync.Mutex
	run := statusRun{sections: map[string]string{}}

	restore := proc.Observe(func(invocation proc.Invocation) {
		mu.Lock()
		defer mu.Unlock()
		run.commands = append(run.commands, strings.Join(invocation.Argv, " "))
	})
	defer restore()

	ctx := withRunMemo(t.Context())
	sections := statusSections(newStatusFacts(ctx))
	for i, section := range sections {
		sections[i].Render = func(ctx context.Context) string {
			text := section.Render(ctx)
			mu.Lock()
			defer mu.Unlock()
			run.sections[section.Name] = text
			return text
		}
	}
	if err := streamSections(ctx, io.Discard, sections); err != nil {
		t.Fatalf("streamSections() error: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	slices.Sort(run.commands)
	return run
}

// commandsStarting returns the commands that start with prefix.
func commandsStarting(commands []string, prefix string) []string {
	var matching []string
	for _, command := range commands {
		if strings.HasPrefix(command, prefix) {
			matching = append(matching, command)
		}
	}
	return matching
}

// duplicates returns the entries that occur more than once.
func duplicates(sorted []string) []string {
	var repeated []string
	for i := 1; i < len(sorted); i++ {
		if sorted[i] == sorted[i-1] && !slices.Contains(repeated, sorted[i]) {
			repeated = append(repeated, sorted[i])
		}
	}
	return repeated
}

// cachedSections are the sections whose text is fully determined by the
// fake machine; the others report live figures (memory in use, free disk
// space) that may differ between two runs.
var cachedSections = []string{
	"gpu", "runtimes", "databases", "ai-agents", "package-managers", "packages", "cloud-native", "projects",
}

// Budgets for the fake machine. They are a few above what the runs need
// today, so that one more probe per tool or per repository is caught.
const (
	// coldProcessBudget bounds a run with nothing cached: about two
	// processes per fake tool and per repository.
	coldProcessBudget = 48
	// warmProcessBudget bounds a run right after another one: one
	// `git status` per repository and one question about git's
	// configuration. Nothing else has to be asked again.
	warmProcessBudget = fakeRepositories + 1
)

func Test_Status_StartsABoundedNumberOfProcesses(t *testing.T) {
	cacheDir := fakeDeveloperMachine(t)
	publicIP := newPublicIPStub(t, "203.0.113.7")

	cold := runStatusSections(t)
	t.Logf("cold: %d child processes", len(cold.commands))
	if repeated := duplicates(cold.commands); len(repeated) != 0 {
		t.Errorf("one run started the same command more than once:\n  %s", strings.Join(repeated, "\n  "))
	}
	if len(cold.commands) > coldProcessBudget {
		t.Errorf("a run with nothing cached started %d processes, over the budget of %d:\n  %s",
			len(cold.commands), coldProcessBudget, strings.Join(cold.commands, "\n  "))
	}
	// However many repositories there are, GitHub is asked about them
	// together.
	if asked := commandsStarting(cold.commands, "gh api "); len(asked) != 1 || !strings.HasPrefix(asked[0], "gh api graphql ") {
		t.Errorf("a run with nothing cached ran gh %d times for %d repositories, want one GraphQL query:\n  %s",
			len(asked), fakeRepositories, strings.Join(asked, "\n  "))
	}
	for _, want := range []string{"Go (1.99.0)", "repo-a", "dev/repo-a", "npm:", "2 packages", "Public IP: 203.0.113.7"} {
		if text := strings.Join(slices.Collect(maps.Values(cold.sections)), ""); !strings.Contains(text, want) {
			t.Errorf("the report lacks %q: the fake machine was not inspected", want)
		}
	}

	// The next run of allbctl: nothing remembered in memory.
	updateAnswers = answerCacheIn(cacheDir, newTestClock(), false)
	warm := runStatusSections(t)
	t.Logf("warm: %d child processes: %v", len(warm.commands), warm.commands)
	if len(warm.commands) > warmProcessBudget {
		t.Errorf("a run right after another started %d processes, over the budget of %d:\n  %s",
			len(warm.commands), warmProcessBudget, strings.Join(warm.commands, "\n  "))
	}
	if repeated := duplicates(warm.commands); len(repeated) != 0 {
		t.Errorf("the second run started the same command more than once:\n  %s", strings.Join(repeated, "\n  "))
	}
	// Nothing about the network changed: nobody is asked for the public
	// address a second time, and it is still shown.
	if got := publicIP.requests.Load(); got != 1 {
		t.Errorf("the public address was asked for %d times in two runs on one network, want once", got)
	}
	if !strings.Contains(warm.sections["network"], "Public IP: 203.0.113.7") {
		t.Errorf("the second run does not show the public address:\n%s", warm.sections["network"])
	}
	for _, name := range cachedSections {
		if warm.sections[name] != cold.sections[name] {
			t.Errorf("the %s section differs when served from the cache:\n--- uncached\n%s--- cached\n%s",
				name, cold.sections[name], warm.sections[name])
		}
	}

	// --refresh asks everything again.
	updateAnswers = answerCacheIn(cacheDir, newTestClock(), true)
	refreshed := runStatusSections(t)
	if got := publicIP.requests.Load(); got != 2 {
		t.Errorf("the public address was asked for %d times after --refresh, want 2", got)
	}
	if !slices.Equal(refreshed.commands, cold.commands) {
		t.Errorf("--refresh started %d processes, a run with nothing cached %d; want the same commands",
			len(refreshed.commands), len(cold.commands))
	}
}

func Test_Status_CachesNothingACredentialedCallAnswered(t *testing.T) {
	cacheDir := fakeDeveloperMachine(t)
	run := runStatusSections(t)
	for _, want := range []string{"aws sts get-caller-identity --profile default", "gh api "} {
		if !slices.ContainsFunc(run.commands, func(command string) bool { return strings.HasPrefix(command, want) }) {
			t.Fatalf("the run did not make the credentialed call %q: %v", want, run.commands)
		}
	}

	cached := cacheFileContents(t, cacheDir)
	if len(cached) == 0 {
		t.Fatalf("the run cached nothing under %s", cacheDir)
	}
	for _, content := range cached {
		// The account and role AWS answered with, and everything of a
		// check run but its name and conclusion.
		for _, leaked := range []string{"222222222222", "assumed-role", "private-run-id", "details_url"} {
			if strings.Contains(content, leaked) {
				t.Errorf("a cache entry holds %q, part of the answer to a credentialed call:\n%s", leaked, content)
			}
		}
	}
}
