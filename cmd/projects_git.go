package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// Inspecting a repository used to take six or seven git processes (is it
// dirty, has it commits, an upstream, unpushed commits, which branch, which
// remote) and one authenticated GitHub API call. With some fifty
// repositories that was several hundred processes per `allbctl status`, all
// started at once. Now one `git status` answers every local question, the
// remote is remembered until the repository's configuration changes, and
// the CI status is remembered for a few minutes and, when it has to be
// asked for, asked for all repositories at once (see projects_ci_batch.go).
const (
	// projectWorkers bounds how many repositories git inspects at the same
	// time.
	projectWorkers = 8
	// ciWorkers bounds how many GitHub API calls are in flight. They wait
	// for the network rather than for a processor.
	ciWorkers = 24

	// ciStatusTTL is how long the CI status of a branch is served from the
	// cache. A failed look-up (no network, not signed in) is remembered
	// just as long.
	ciStatusTTL = 10 * time.Minute
	// ciLookupTimeout bounds one GitHub API call: without a network the
	// summary must not wait for it.
	ciLookupTimeout = 5 * time.Second
	// remoteRepoTTL is how long a repository's remote is served from the
	// cache while its git configuration is unchanged.
	remoteRepoTTL = 24 * time.Hour

	// ciCheckRunsPerPage is how many check runs of a commit the
	// one-repository look-up reads: the most GitHub returns at once.
	ciCheckRunsPerPage = 100

	answerKindCIStatus   = "ci-status"
	answerKindRemoteRepo = "remote-repo"

	githubCLI = "gh"
)

// repoState is what one `git status --porcelain=v2 --branch` says about a
// repository.
type repoState struct {
	// HasCommits is false in a repository whose first commit is yet to be made.
	HasCommits bool
	// Head is the commit HEAD points to; "" without commits.
	Head string
	// Branch is the checked-out branch; "" for a detached HEAD.
	Branch string
	// HasUpstream is whether the branch tracks a remote branch that exists.
	HasUpstream bool
	// Ahead is the number of commits the upstream does not have.
	Ahead int
	// Changed counts staged, unstaged and unmerged entries; Untracked the
	// untracked ones (directories collapsed, as git lists them by default).
	Changed   int
	Untracked int
}

// Markers of `git status --porcelain=v2 --branch` output.
const (
	porcelainHeadPrefix     = "# branch.head "
	porcelainOIDPrefix      = "# branch.oid "
	porcelainAheadPrefix    = "# branch.ab "
	porcelainInitialOID     = "(initial)"
	porcelainDetachedHead   = "(detached)"
	porcelainUntrackedEntry = "? "
)

// parseRepoState reads `git status --porcelain=v2 --branch` output.
func parseRepoState(output string) repoState {
	var state repoState
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, porcelainOIDPrefix):
			if oid := strings.TrimPrefix(line, porcelainOIDPrefix); oid != porcelainInitialOID {
				state.HasCommits, state.Head = true, oid
			}
		case strings.HasPrefix(line, porcelainHeadPrefix):
			if head := strings.TrimPrefix(line, porcelainHeadPrefix); head != porcelainDetachedHead {
				state.Branch = head
			}
		case strings.HasPrefix(line, porcelainAheadPrefix):
			// Only printed when the upstream branch exists: "+2 -0".
			state.HasUpstream = true
			state.Ahead = parseAheadCount(strings.TrimPrefix(line, porcelainAheadPrefix))
		case strings.HasPrefix(line, porcelainUntrackedEntry):
			state.Untracked++
		case isPorcelainChange(line):
			state.Changed++
		}
	}
	return state
}

// isPorcelainChange reports whether line is a changed ("1"), renamed or
// copied ("2") or unmerged ("u") entry.
func isPorcelainChange(line string) bool {
	return strings.HasPrefix(line, "1 ") || strings.HasPrefix(line, "2 ") || strings.HasPrefix(line, "u ")
}

// parseAheadCount reads the ahead count of "+<ahead> -<behind>".
func parseAheadCount(counts string) int {
	ahead, _, _ := strings.Cut(counts, " ")
	n, err := strconv.Atoi(strings.TrimPrefix(ahead, "+"))
	if err != nil {
		return 0
	}
	return n
}

// dirtyReasons are the local reasons the repository is dirty. In a
// repository without commits the upstream questions do not apply.
func (s repoState) dirtyReasons() DirtyReason {
	var reasons DirtyReason
	if s.Changed+s.Untracked > 0 {
		reasons |= DirtyUncommittedChanges
	}
	switch {
	case !s.HasCommits:
	case !s.HasUpstream:
		reasons |= DirtyNoUpstream
	case s.Ahead > 0:
		reasons |= DirtyUnpushedCommits
	}
	return reasons
}

// Whether untracked files are listed one by one or by directory.
const (
	untrackedByDirectory = false
	untrackedEveryFile   = true
)

// readRepoState asks git about repoPath; nothing is known about a
// repository git fails in. With everyFile, untracked files are counted one
// by one instead of by directory, whatever git is configured to show.
func readRepoState(ctx context.Context, repoPath string, everyFile bool) repoState {
	args := []string{"status", "--porcelain=v2", "--branch"}
	if everyFile {
		args = append(args, "--untracked-files=all")
	}
	output, err := git(ctx, repoPath, args...)
	if err != nil {
		return repoState{}
	}
	return parseRepoState(string(output))
}

// untrackedFilesOption is the git setting that hides untracked files from
// `git status`, or shows them by directory.
const untrackedFilesOption = "status.showUntrackedFiles"

// repoInspector inspects the repositories of one run of allbctl.
type repoInspector struct {
	ci *ciLookup
	// untrackedConfigured reports whether the user's or the system's git
	// configuration sets untrackedFilesOption.
	untrackedConfigured func() bool
}

// newRepoInspector returns an inspector that looks CI up with ci.
func newRepoInspector(ctx context.Context, ci *ciLookup) *repoInspector {
	return &repoInspector{
		ci: ci,
		untrackedConfigured: sync.OnceValue(func() bool {
			// Asked outside any repository: the user's and the system's
			// configuration, with everything they include.
			value, err := proc.OutputString(ctx, gitBinary, "-C", userHomeDir(), "config", "--get", untrackedFilesOption)
			return err == nil && value != ""
		}),
	}
}

// oneStatusSuffices reports whether a single `git status` that lists every
// untracked file answers both "is the repository dirty" and "how many
// files". It does unless git is configured to hide untracked files or to
// show them differently: then whether a repository counts as dirty follows
// that configuration, and the files are counted separately.
func (r *repoInspector) oneStatusSuffices(repoPath string) bool {
	return !r.untrackedConfigured() && !configMentionsUntracked(repoConfigFiles(repoPath))
}

// configMentionsUntracked reports whether any of the git configuration
// files sets untrackedFilesOption, or includes other files that might.
func configMentionsUntracked(files []string) bool {
	for _, file := range files {
		content, err := os.ReadFile(filepath.Clean(file))
		if err != nil {
			continue
		}
		text := strings.ToLower(string(content))
		if strings.Contains(text, "showuntrackedfiles") || strings.Contains(text, "[include") {
			return true
		}
	}
	return false
}

// repoConfigFiles lists the configuration files of the repository at
// repoPath itself, also for a worktree or submodule, whose .git is a file
// pointing elsewhere.
func repoConfigFiles(repoPath string) []string {
	gitDir := filepath.Join(repoPath, ".git")
	if pointer, err := os.ReadFile(filepath.Clean(gitDir)); err == nil {
		// "gitdir: <path>", relative to the repository.
		if target, ok := strings.CutPrefix(strings.TrimSpace(string(pointer)), "gitdir:"); ok {
			gitDir = resolveAgainst(repoPath, strings.TrimSpace(target))
		}
	}

	files := []string{filepath.Join(gitDir, "config"), filepath.Join(gitDir, "config.worktree")}
	if common := readFileIn(gitDir, "commondir"); common != "" {
		files = append(files, filepath.Join(resolveAgainst(gitDir, common), "config"))
	}
	return files
}

// readFileIn returns the trimmed content of the file called name directly
// in dir, or "" when it cannot be read.
func readFileIn(dir, name string) string {
	file, err := os.OpenInRoot(dir, name)
	if err != nil {
		return ""
	}
	content, readErr := io.ReadAll(file)
	if err := errors.Join(readErr, file.Close()); err != nil {
		return ""
	}
	return strings.TrimSpace(string(content))
}

// gitConfigFiles lists the files that decide what `git remote get-url`
// answers in repoPath: the repository's own configuration and the user's.
func gitConfigFiles(repoPath, home string, getenv func(string) string) []string {
	files := repoConfigFiles(repoPath)
	if global := getenv("GIT_CONFIG_GLOBAL"); global != "" {
		files = append(files, global)
	}
	xdg := getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	return append(files, filepath.Join(home, ".gitconfig"), filepath.Join(xdg, "git", "config"))
}

// resolveAgainst returns path, taken relative to base unless it is absolute.
func resolveAgainst(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(base, path)
}

// getRemoteRepo gets the remote repository (user/repo) from git remote
// origin. The answer is remembered until the repository's or the user's git
// configuration changes.
func getRemoteRepo(ctx context.Context, repoPath string) string {
	question := toolQuestion{
		Kind:  answerKindRemoteRepo,
		Name:  repoPath,
		Bin:   gitBinary,
		State: fileState(gitConfigFiles(repoPath, userHomeDir(), os.Getenv)...),
		TTL:   remoteRepoTTL,
	}
	remote, err := cachedToolAnswer(ctx, question, func(ctx context.Context) (string, error) {
		output, err := git(ctx, repoPath, "remote", "get-url", "origin")
		if errors.Is(err, proc.ErrTimeout) {
			return "", err
		}
		// Without a remote called origin git prints nothing: that is an
		// answer, not a failure.
		return parseRemoteRepo(strings.TrimSpace(string(output))), nil
	})
	if err != nil {
		return ""
	}
	return remote
}

// ciAnswer is the CI status of one branch as it is cached: the aggregate
// status and the check runs it was derived from. Both are what
// `status projects -v` prints; nothing else of the API response is kept.
type ciAnswer struct {
	Status string    `json:"status"`
	Checks []CICheck `json:"checks"`
}

// ciLookup asks GitHub for check runs on behalf of one run of allbctl. Once
// a call has timed out the network is taken to be unreachable, and the
// remaining repositories are not asked at all.
type ciLookup struct {
	// query returns the check runs of ref in remoteRepo.
	query func(ctx context.Context, remoteRepo, ref string) ([]CICheck, error)
	// batch answers for many branches with one request; nil when every
	// branch is to be asked about on its own.
	batch ciBatchQuery
	// available reports whether there is anything to ask with.
	available func() bool

	unreachable atomic.Bool

	mu sync.Mutex
	// batched holds what prefetch learned and status has not yet asked for.
	batched map[ciBranch]ciBranchAnswer
}

// errCIUnreachable is the failure of a look-up that was not attempted.
var errCIUnreachable = errors.New("GitHub was not asked: an earlier look-up in this run timed out")

// newCILookup returns a look-up that asks the GitHub CLI.
func newCILookup() *ciLookup {
	return &ciLookup{
		query:     queryGitHubCheckRuns,
		batch:     queryGitHubCheckRunsBatch,
		available: func() bool { return exists(githubCLI) },
	}
}

// queryGitHubCheckRuns asks the GitHub API, through gh and with the user's
// credentials, for the check runs of ref that were not skipped.
func queryGitHubCheckRuns(ctx context.Context, remoteRepo, ref string) ([]CICheck, error) {
	ctx, cancel := context.WithTimeout(ctx, ciLookupTimeout)
	defer cancel()

	out, err := proc.Output(ctx, githubCLI, "api",
		// A page holds 30 check runs unless more are asked for.
		fmt.Sprintf("repos/%s/commits/%s/check-runs?per_page=%d", remoteRepo, ref, ciCheckRunsPerPage),
		"--jq", `[.check_runs[] | select(.conclusion != "skipped") | {name: .name, conclusion: (.conclusion // "")}]`,
	)
	if err != nil {
		return nil, err
	}

	var checks []CICheck
	if err := json.Unmarshal(out, &checks); err != nil {
		return nil, fmt.Errorf("reading the check runs of %s: %w", remoteRepo, err)
	}
	return checks, nil
}

// status returns the aggregate CI status ("success", "failure", "pending",
// or "" when unknown) of branch in remoteRepo, and its check runs. head is
// the commit the local branch is at: a new commit asks again. The answer is
// otherwise served from the cache for ciStatusTTL.
func (l *ciLookup) status(ctx context.Context, remoteRepo, branch, head string) (string, []CICheck) {
	if remoteRepo == "" || branch == "" || !l.available() {
		return "", nil
	}

	query := ciCacheQuery(ciBranch{Repo: remoteRepo, Branch: branch}, head)
	answer, err := cachedAnswerFor(ctx, updateAnswers, query, func(ctx context.Context) (ciAnswer, error) {
		return l.ask(ctx, remoteRepo, branch)
	})
	if err != nil {
		return "", nil
	}
	return answer.Status, answer.Checks
}

// ask returns what a batch already learned about the branch and otherwise
// makes the API call, unless the network already proved unreachable.
func (l *ciLookup) ask(ctx context.Context, remoteRepo, branch string) (ciAnswer, error) {
	checks, err := l.checkRuns(ctx, remoteRepo, branch)
	if err != nil {
		return ciAnswer{}, err
	}
	return summarizeChecks(checks), nil
}

// checkRuns returns the check runs of branch that were not skipped.
func (l *ciLookup) checkRuns(ctx context.Context, remoteRepo, branch string) ([]CICheck, error) {
	if batched, ok := l.takeBatched(ciBranch{Repo: remoteRepo, Branch: branch}); ok {
		return batched.checks, batched.err
	}
	if l.unreachable.Load() {
		return nil, errCIUnreachable
	}

	checks, err := l.query(ctx, remoteRepo, branch)
	if errors.Is(err, proc.ErrTimeout) {
		l.unreachable.Store(true)
	}
	return checks, err
}

// summarizeChecks derives the aggregate status of check runs.
func summarizeChecks(checks []CICheck) ciAnswer {
	if len(checks) == 0 {
		return ciAnswer{}
	}

	conclusions := make([]string, len(checks))
	for i, check := range checks {
		conclusions[i] = check.Conclusion
	}
	return ciAnswer{Status: parseCICheckRuns(conclusions), Checks: checks}
}
