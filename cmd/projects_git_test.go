package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// Sample `git status --porcelain=v2 --branch` output (git 2.4x).
const (
	sampleStatusClean = "# branch.oid 8a9f5d01065b9f53b3383532971998b5740fb8d4\n" +
		"# branch.head main\n" +
		"# branch.upstream origin/main\n" +
		"# branch.ab +0 -0\n"
	sampleStatusAheadAndChanged = "# branch.oid 8a9f5d01065b9f53b3383532971998b5740fb8d4\n" +
		"# branch.head main\n" +
		"# branch.upstream origin/main\n" +
		"# branch.ab +2 -1\n" +
		"1 .M N... 100644 100644 100644 78981922613b2afb6025042ff6bd878ac1994e85 78981922613b2afb6025042ff6bd878ac1994e85 a\n" +
		"2 R. N... 100644 100644 100644 61780798228d17af2d34fce4cfbdf35556832472 61780798228d17af2d34fce4cfbdf35556832472 R100 b2\tb\n" +
		"u UU N... 100644 100644 100644 100644 78981922613b2afb6025042ff6bd878ac1994e85 " +
		"61780798228d17af2d34fce4cfbdf35556832472 61780798228d17af2d34fce4cfbdf35556832472 c\n" +
		"? notes.txt\n" +
		"? scratch/\n"
	sampleStatusNoUpstream = "# branch.oid 8a9f5d01065b9f53b3383532971998b5740fb8d4\n" +
		"# branch.head feature\n"
	// The upstream is configured but its branch is gone: no "branch.ab".
	sampleStatusUpstreamGone = "# branch.oid 8a9f5d01065b9f53b3383532971998b5740fb8d4\r\n" +
		"# branch.head main\r\n" +
		"# branch.upstream origin/main\r\n"
	sampleStatusDetached = "# branch.oid 8a9f5d01065b9f53b3383532971998b5740fb8d4\n" +
		"# branch.head (detached)\n"
	sampleStatusNoCommits = "# branch.oid (initial)\n" +
		"# branch.head main\n" +
		"? README.md\n"
)

func TestParseRepoState(t *testing.T) {
	const head = "8a9f5d01065b9f53b3383532971998b5740fb8d4"
	tests := []struct {
		name        string
		output      string
		want        repoState
		wantReasons DirtyReason
	}{
		{
			"clean and in step with its upstream", sampleStatusClean,
			repoState{HasCommits: true, Head: head, Branch: "main", HasUpstream: true}, 0,
		},
		{
			"ahead with changed, renamed, unmerged and untracked entries", sampleStatusAheadAndChanged,
			repoState{HasCommits: true, Head: head, Branch: "main", HasUpstream: true, Ahead: 2, Changed: 3, Untracked: 2},
			DirtyUncommittedChanges | DirtyUnpushedCommits,
		},
		{
			"a branch without an upstream", sampleStatusNoUpstream,
			repoState{HasCommits: true, Head: head, Branch: "feature"}, DirtyNoUpstream,
		},
		{
			"an upstream whose branch is gone, with CRLF line endings", sampleStatusUpstreamGone,
			repoState{HasCommits: true, Head: head, Branch: "main"}, DirtyNoUpstream,
		},
		{
			"a detached HEAD", sampleStatusDetached,
			repoState{HasCommits: true, Head: head}, DirtyNoUpstream,
		},
		{
			"before the first commit the upstream questions do not apply", sampleStatusNoCommits,
			repoState{Branch: "main", Untracked: 1}, DirtyUncommittedChanges,
		},
		{"git failed", "", repoState{}, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseRepoState(tt.output)
			if got != tt.want {
				t.Errorf("parseRepoState() = %+v, want %+v", got, tt.want)
			}
			if reasons := got.dirtyReasons(); reasons != tt.wantReasons {
				t.Errorf("dirtyReasons() = %s, want %s", reasons, tt.wantReasons)
			}
		})
	}
}

func TestRepoConfigFiles(t *testing.T) {
	root := t.TempDir()

	plain := filepath.Join(root, "plain")
	mustMkdirAll(t, filepath.Join(plain, ".git"))
	if got := repoConfigFiles(plain); !slices.Contains(got, filepath.Join(plain, ".git", "config")) {
		t.Errorf("repoConfigFiles(plain) = %v, lacks the repository's config", got)
	}

	// A linked worktree: .git is a file pointing into the main repository,
	// whose configuration it shares through "commondir".
	mainGitDir := filepath.Join(root, "main", ".git")
	worktreeGitDir := filepath.Join(mainGitDir, "worktrees", "feature")
	writeTestFile(t, filepath.Join(worktreeGitDir, "commondir"), "../..\n")
	worktree := filepath.Join(root, "feature")
	writeTestFile(t, filepath.Join(worktree, ".git"), "gitdir: "+worktreeGitDir+"\n")

	got := repoConfigFiles(worktree)
	for _, want := range []string{filepath.Join(worktreeGitDir, "config.worktree"), filepath.Join(mainGitDir, "config")} {
		if !slices.Contains(got, want) {
			t.Errorf("repoConfigFiles(worktree) = %v, lacks %s", got, want)
		}
	}
}

func TestGitConfigFiles_IncludesTheUsersConfiguration(t *testing.T) {
	home := filepath.Join("home", "dev")
	env := map[string]string{"GIT_CONFIG_GLOBAL": filepath.Join("etc", "gitconfig-ci")}
	got := gitConfigFiles(filepath.Join("src", "repo"), home, func(key string) string { return env[key] })

	for _, want := range []string{
		filepath.Join("src", "repo", ".git", "config"),
		filepath.Join("etc", "gitconfig-ci"),
		filepath.Join(home, ".gitconfig"),
		filepath.Join(home, ".config", "git", "config"),
	} {
		if !slices.Contains(got, want) {
			t.Errorf("gitConfigFiles() = %v, lacks %s", got, want)
		}
	}

	env["XDG_CONFIG_HOME"] = filepath.Join("xdg", "config")
	got = gitConfigFiles(filepath.Join("src", "repo"), home, func(key string) string { return env[key] })
	if want := filepath.Join("xdg", "config", "git", "config"); !slices.Contains(got, want) {
		t.Errorf("gitConfigFiles() with XDG_CONFIG_HOME = %v, lacks %s", got, want)
	}
}

func TestConfigMentionsUntracked(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name    string
		content string
		want    bool
	}{
		{"an ordinary repository", "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = https://example.test/dev/repo.git\n", false},
		{"untracked files hidden", "[status]\n\tshowUntrackedFiles = no\n", true},
		{"another file included", "[include]\n\tpath = ~/.gitconfig-work\n", true},
		{"another file included conditionally", "[includeIf \"gitdir:~/work/\"]\n\tpath = ~/.gitconfig-work\n", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(dir, strings.ReplaceAll(tt.name, " ", "-"))
			writeTestFile(t, file, tt.content)
			if got := configMentionsUntracked([]string{filepath.Join(dir, "missing"), file}); got != tt.want {
				t.Errorf("configMentionsUntracked() = %v, want %v", got, tt.want)
			}
		})
	}
}

// fakeGitHub answers check-run queries from a fixed table and records what
// was asked.
type fakeGitHub struct {
	mu     sync.Mutex
	asked  []string
	checks map[string][]CICheck
	err    error
}

func (g *fakeGitHub) query(_ context.Context, remoteRepo, ref string) ([]CICheck, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asked = append(g.asked, remoteRepo+"@"+ref)
	if g.err != nil {
		return nil, g.err
	}
	return g.checks[remoteRepo], nil
}

func (g *fakeGitHub) timesAsked() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.asked)
}

func (g *fakeGitHub) lookup() *ciLookup {
	return &ciLookup{query: g.query, available: func() bool { return true }}
}

func TestCILookup_IsServedFromTheCacheForAFewMinutes(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	github := &fakeGitHub{checks: map[string][]CICheck{
		"dev/app": {{Name: "build", Conclusion: ciSuccess}, {Name: "deploy", Conclusion: ""}},
	}}
	// A new run of allbctl: nothing remembered in memory.
	status := func(head string) (string, []CICheck) {
		updateAnswers = answerCacheIn(dir, clock, false)
		return github.lookup().status(t.Context(), "dev/app", "main", head)
	}

	for range 3 {
		got, checks := status("1111111")
		if got != ciPending || len(checks) != 2 || checks[0].Name != "build" {
			t.Fatalf("status() = %q, %+v; want pending with both checks", got, checks)
		}
	}
	if github.timesAsked() != 1 {
		t.Fatalf("GitHub was asked %d times in three runs, want once", github.timesAsked())
	}

	// A new commit on the branch is another question.
	status("2222222")
	if github.timesAsked() != 2 {
		t.Errorf("GitHub was asked %d times after a new commit, want 2", github.timesAsked())
	}

	clock.Advance(ciStatusTTL + time.Second)
	status("2222222")
	if github.timesAsked() != 3 {
		t.Errorf("GitHub was asked %d times after the answer expired, want 3", github.timesAsked())
	}

	updateAnswers = answerCacheIn(dir, clock, true)
	github.lookup().status(t.Context(), "dev/app", "main", "2222222")
	if github.timesAsked() != 4 {
		t.Errorf("GitHub was asked %d times with --refresh, want 4", github.timesAsked())
	}
}

func TestCILookup_OnlyKeepsWhatIsDisplayed(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	github := &fakeGitHub{checks: map[string][]CICheck{"dev/app": {{Name: "build", Conclusion: ciFailure}}}}
	if got, _ := github.lookup().status(t.Context(), "dev/app", "main", "1111111"); got != ciFailure {
		t.Fatalf("status() = %q, want failure", got)
	}

	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("cache entries = %v, %v; want exactly one", entries, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	var entry struct {
		Data struct {
			Value   map[string]json.RawMessage `json:"value"`
			Failure string                     `json:"failure"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &entry); err != nil {
		t.Fatalf("cache entry is not JSON: %v\n%s", err, raw)
	}
	if len(entry.Data.Value) != 2 || entry.Data.Value["status"] == nil || entry.Data.Value["checks"] == nil {
		t.Errorf("cached value has fields %v, want only status and checks", entry.Data.Value)
	}
	if string(entry.Data.Value["checks"]) != `[{"name":"build","conclusion":"failure"}]` {
		t.Errorf("cached checks = %s, want only their name and conclusion", entry.Data.Value["checks"])
	}
}

func TestCILookup_RemembersThatThereIsNothingToShow(t *testing.T) {
	tests := []struct {
		name   string
		github *fakeGitHub
	}{
		{"a repository without check runs", &fakeGitHub{}},
		{"a failed look-up", &fakeGitHub{err: errors.New("exit status 1")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := newTestClock()
			dir := useUpdateAnswers(t, clock)
			for range 2 {
				updateAnswers = answerCacheIn(dir, clock, false)
				if got, checks := tt.github.lookup().status(t.Context(), "dev/app", "main", "1111111"); got != "" || checks != nil {
					t.Errorf("status() = %q, %v; want nothing", got, checks)
				}
			}
			if tt.github.timesAsked() != 1 {
				t.Errorf("GitHub was asked %d times, want once", tt.github.timesAsked())
			}

			clock.Advance(ciStatusTTL + time.Second)
			updateAnswers = answerCacheIn(dir, clock, false)
			tt.github.lookup().status(t.Context(), "dev/app", "main", "1111111")
			if tt.github.timesAsked() != 2 {
				t.Errorf("GitHub was asked %d times after %v, want 2", tt.github.timesAsked(), ciStatusTTL)
			}
		})
	}
}

func TestCILookup_DoesNotAskWithoutABranchARemoteOrTheCLI(t *testing.T) {
	useUpdateAnswers(t, newTestClock())
	github := &fakeGitHub{}
	lookup := github.lookup()

	lookup.status(t.Context(), "", "main", "1111111")
	lookup.status(t.Context(), "dev/app", "", "1111111")
	lookup.available = func() bool { return false }
	lookup.status(t.Context(), "dev/app", "main", "1111111")

	if github.timesAsked() != 0 {
		t.Errorf("GitHub was asked %d times, want never: %v", github.timesAsked(), github.asked)
	}
}

func TestCILookup_StopsAskingOnceTheNetworkTimedOut(t *testing.T) {
	useUpdateAnswers(t, newTestClock())
	github := &fakeGitHub{err: fmt.Errorf("gh: %w", proc.ErrTimeout)}
	lookup := github.lookup()

	for i := range 5 {
		if got, _ := lookup.status(t.Context(), fmt.Sprintf("dev/app-%d", i), "main", "1111111"); got != "" {
			t.Errorf("status() = %q, want nothing without a network", got)
		}
	}
	if github.timesAsked() != 1 {
		t.Errorf("GitHub was asked %d times after the first look-up timed out, want once", github.timesAsked())
	}
}

func TestCILookupTimeout_IsShorterThanTheDefault(t *testing.T) {
	if ciLookupTimeout > proc.DefaultTimeout {
		t.Errorf("a CI look-up may take %v, longer than any other command (%v)", ciLookupTimeout, proc.DefaultTimeout)
	}
}

// gitCommandsIn counts the git commands run for the repository at path
// while fn runs.
func gitCommandsIn(t *testing.T, path string, fn func()) []string {
	t.Helper()
	var mu sync.Mutex
	var commands []string
	restore := proc.Observe(func(invocation proc.Invocation) {
		if len(invocation.Argv) < 3 || invocation.Argv[0] != gitBinary || invocation.Argv[2] != path {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		commands = append(commands, strings.Join(invocation.Argv[3:], " "))
	})
	defer restore()
	fn()

	mu.Lock()
	defer mu.Unlock()
	return slices.Clone(commands)
}

// newInspector returns an inspector for a host whose git configuration says
// nothing about untracked files, with a fake GitHub.
func newInspector(github *fakeGitHub) *repoInspector {
	return &repoInspector{ci: github.lookup(), untrackedConfigured: func() bool { return false }}
}

// dirtyClone creates a clone of a throwaway remote with one unpushed
// commit, one modified file and three untracked files in a directory.
func dirtyClone(t *testing.T) string {
	t.Helper()
	remote, local := t.TempDir(), t.TempDir()
	runGit(t, remote, "init", "--bare")
	runGit(t, local, "clone", remote, ".")
	runGit(t, local, "remote", "set-url", "origin", "https://example.test/dev/app.git")
	writeTestFile(t, filepath.Join(local, "file.txt"), "one")
	runGit(t, local, "add", ".")
	runGit(t, local, "commit", "-m", "initial")
	runGit(t, local, "push", remote, "HEAD:refs/heads/trunk")
	runGit(t, local, "fetch", remote, "refs/heads/trunk:refs/remotes/origin/trunk")
	runGit(t, local, "branch", "--set-upstream-to=origin/trunk")

	writeTestFile(t, filepath.Join(local, "file.txt"), "two")
	runGit(t, local, "commit", "-am", "unpushed")
	writeTestFile(t, filepath.Join(local, "file.txt"), "three")
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		writeTestFile(t, filepath.Join(local, "notes", name), "note")
	}
	return local
}

func TestInspectRepos_AsksGitOncePerRepository(t *testing.T) {
	useUpdateAnswers(t, newTestClock())
	local := dirtyClone(t)
	github := &fakeGitHub{checks: map[string][]CICheck{"dev/app": {{Name: "build", Conclusion: ciSuccess}}}}

	var repos []RepoInfo
	commands := gitCommandsIn(t, local, func() {
		repos = inspectRepos(t.Context(), []string{local}, newInspector(github))
	})

	if len(repos) != 1 {
		t.Fatalf("inspectRepos() returned %d repositories, want 1", len(repos))
	}
	repo := repos[0]
	wantReasons := DirtyUncommittedChanges | DirtyUnpushedCommits
	if !repo.Dirty || repo.DirtyReasons != wantReasons {
		t.Errorf("dirty = %v %s, want %s", repo.Dirty, repo.DirtyReasons, wantReasons)
	}
	if repo.UncommittedFiles != 1 || repo.UntrackedFiles != 3 || repo.UnpushedCommits != 1 {
		t.Errorf("counts = %d changed, %d untracked, %d unpushed; want 1, 3 and 1",
			repo.UncommittedFiles, repo.UntrackedFiles, repo.UnpushedCommits)
	}
	if repo.RemoteRepo != "dev/app" || repo.CIStatus != ciSuccess {
		t.Errorf("remote = %q, CI = %q; want dev/app with green CI", repo.RemoteRepo, repo.CIStatus)
	}

	want := []string{"remote get-url origin", "status --porcelain=v2 --branch --untracked-files=all"}
	slices.Sort(commands)
	if !slices.Equal(commands, want) {
		t.Errorf("git ran %q, want only %q", commands, want)
	}
	if len(github.asked) != 1 || !strings.HasPrefix(github.asked[0], "dev/app@") {
		t.Errorf("GitHub was asked %v, want the one branch of dev/app", github.asked)
	}

	// The second run only needs to know what changed locally.
	commands = gitCommandsIn(t, local, func() {
		inspectRepos(t.Context(), []string{local}, newInspector(github))
	})
	if !slices.Equal(commands, want[1:]) {
		t.Errorf("the second run ran git %q, want only %q", commands, want[1:])
	}
	if github.timesAsked() != 1 {
		t.Errorf("the second run asked GitHub again (%d look-ups)", github.timesAsked())
	}
}

func TestInspectRepos_FollowsGitsUntrackedFilesSetting(t *testing.T) {
	useUpdateAnswers(t, newTestClock())
	local := t.TempDir()
	runGit(t, local, "init")
	writeTestFile(t, filepath.Join(local, "tracked.txt"), "one")
	runGit(t, local, "add", ".")
	runGit(t, local, "commit", "-m", "initial")
	writeTestFile(t, filepath.Join(local, "notes", "a.txt"), "note")
	writeTestFile(t, filepath.Join(local, "notes", "b.txt"), "note")

	inspect := func() RepoInfo {
		t.Helper()
		repos := inspectRepos(t.Context(), []string{local}, newInspector(&fakeGitHub{}))
		if len(repos) != 1 {
			t.Fatalf("inspectRepos() returned %d repositories, want 1", len(repos))
		}
		return repos[0]
	}

	if repo := inspect(); repo.DirtyReasons&DirtyUncommittedChanges == 0 || repo.UntrackedFiles != 2 {
		t.Errorf("by default: reasons %s, %d untracked; want uncommitted changes and 2 files", repo.DirtyReasons, repo.UntrackedFiles)
	}

	// The repository hides untracked files: they no longer make it dirty,
	// exactly as `git status` no longer lists them.
	runGit(t, local, "config", "status.showUntrackedFiles", "no")
	if repo := inspect(); repo.DirtyReasons&DirtyUncommittedChanges != 0 {
		t.Errorf("with status.showUntrackedFiles=no: reasons %s, want no uncommitted changes", repo.DirtyReasons)
	}
}

func TestGetRemoteRepo_IsRememberedUntilTheConfigurationChanges(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	local := t.TempDir()
	runGit(t, local, "init")
	runGit(t, local, "remote", "add", "origin", "https://example.test/dev/app.git")

	remote := func() (string, []string) {
		var got string
		updateAnswers = answerCacheIn(dir, clock, false)
		commands := gitCommandsIn(t, local, func() { got = getRemoteRepo(t.Context(), local) })
		return got, commands
	}

	if got, _ := remote(); got != "dev/app" {
		t.Fatalf("getRemoteRepo() = %q, want dev/app", got)
	}
	if got, commands := remote(); got != "dev/app" || len(commands) != 0 {
		t.Errorf("second run: %q after running git %q; want dev/app from the cache", got, commands)
	}

	// Changing the remote rewrites .git/config. Its size differs, so the
	// change is seen whatever the resolution of the file's timestamp.
	runGit(t, local, "remote", "set-url", "origin", "https://example.test/dev/renamed-app.git")
	if got, commands := remote(); got != "dev/renamed-app" || len(commands) != 1 {
		t.Errorf("after set-url: %q after running git %q; want dev/renamed-app, asked once", got, commands)
	}
}

func TestGetRemoteRepo_NoOriginIsAnAnswer(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	local := t.TempDir()
	runGit(t, local, "init")

	asked := 0
	for range 2 {
		updateAnswers = answerCacheIn(dir, clock, false)
		commands := gitCommandsIn(t, local, func() {
			if got := getRemoteRepo(t.Context(), local); got != "" {
				t.Errorf("getRemoteRepo() = %q, want none", got)
			}
		})
		asked += len(commands)
	}
	if asked != 1 {
		t.Errorf("git was asked %d times for a remote that is not there, want once", asked)
	}
}
