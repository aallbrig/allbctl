package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"

	"github.com/aallbrig/allbctl/pkg/cache"
	"github.com/aallbrig/allbctl/pkg/fsscan"
	"github.com/aallbrig/allbctl/pkg/languages"
	"github.com/aallbrig/allbctl/pkg/outputschema"
	"github.com/aallbrig/allbctl/pkg/proc"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

var (
	allFlag       bool
	dirtyFlag     bool
	cleanFlag     bool
	limitFlag     int
	verboseFlag   bool
	languagesFlag bool
	showLanguages bool // computed in Run; true when language data should be gathered/displayed
)

// Display modes of `status projects`, chosen by its flags.
const (
	projectsModeSummary = "summary"
	projectsModeDirty   = "dirty"
	projectsModeClean   = "clean"
	projectsModeAll     = "all"
)

// Aggregate CI states, and the GitHub check-run conclusions they share
// names with.
const (
	ciSuccess = "success"
	ciFailure = "failure"
	ciPending = "pending"
)

const (
	gitBinary = "git"

	repoTimeLayout = "2006-01-02 15:04 MST -0700"

	// defaultRecentProjects is how many recently touched repos the summary
	// lists when --limit is not given.
	defaultRecentProjects = 5
)

// DirtyReason is a bitmask describing why a repo is considered dirty
type DirtyReason uint

// The reasons a repository can be dirty; a repo may have several at once.
const (
	DirtyUncommittedChanges DirtyReason = 1 << iota // has staged, unstaged, or untracked changes
	DirtyUnpushedCommits                            // has commits not yet pushed to upstream
	DirtyNoUpstream                                 // current branch has no remote tracking branch
	DirtyCIFailed                                   // remote CI has a failed check on this branch
	DirtyCIPending                                  // remote CI has an in-progress check on this branch
)

// Labels returns a human-readable label for every reason set in r.
func (r DirtyReason) Labels() []string {
	var labels []string
	if r&DirtyUncommittedChanges != 0 {
		labels = append(labels, "uncommitted changes")
	}
	if r&DirtyUnpushedCommits != 0 {
		labels = append(labels, "unpushed commits")
	}
	if r&DirtyNoUpstream != 0 {
		labels = append(labels, "no upstream")
	}
	if r&DirtyCIFailed != 0 {
		labels = append(labels, "ci failed")
	}
	if r&DirtyCIPending != 0 {
		labels = append(labels, "ci pending")
	}
	return labels
}

func (r DirtyReason) String() string {
	labels := r.Labels()
	if len(labels) == 0 {
		return ""
	}
	return "[" + strings.Join(labels, ", ") + "]"
}

// ProjectsCmd represents the projects command
var ProjectsCmd = &cobra.Command{
	Use:   "projects",
	Short: "Display git repositories in ~/src",
	Long: `Display the git repositories found in the ~/src directory.

By default it lists every repository, most recently touched first, under the
'Projects:' totals line that 'allbctl status' also prints ('allbctl status'
itself only lists the five most recently touched). Use --limit to list fewer.
Dirty repos are marked with an asterisk (*).

Examples:
  allbctl status projects                        # List every repo
  allbctl status projects --limit 5              # The five most recently touched, as in 'allbctl status'
  allbctl status projects --all                  # List every repo with detailed totals
  allbctl status projects --dirty                # Show only dirty repos
  allbctl status projects --clean                # Show only clean repos
  allbctl status projects --dirty -v             # Show dirty repos with their changed files
  allbctl status projects --all --languages      # Show all repos with language breakdown
  allbctl status projects -v --languages=false   # Verbose without language breakdown
  allbctl status projects --dirty --limit 5      # Show at most five dirty repos

--all, --dirty and --clean select which repos are listed and cannot be combined.`,
	Args: noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if err := validateProjectsFlags(allFlag, dirtyFlag, cleanFlag, limitFlag); err != nil {
			return err
		}

		ctx, span := otel.Tracer(tracerName).Start(commandContext(cmd), "status.projects")
		defer span.End()

		langExplicit := cmd.Flags().Changed("languages")
		showLanguages = languagesFlag && (verboseFlag || langExplicit)

		switch {
		case jsonRequested():
			data := gatherProjectsData(ctx, projectsQuery{Mode: projectsDisplayMode(), Limit: limitFlag})
			if err := emitJSON(cmd, outputschema.KindStatusProjects, &data); err != nil {
				return err
			}
		case allFlag || dirtyFlag || cleanFlag || verboseFlag || (langExplicit && languagesFlag):
			printProjectsSummary(ctx)
		default:
			// Every project (no limit), unless --limit is specified.
			overview := gatherProjects(ctx)
			block := formatProjectsInline(overview, limitFlag)
			if block == "" {
				// Asked for explicitly, so say so rather than print nothing.
				block = overview.Problem + "\n"
			}
			fmt.Print(block)
		}

		telemetry.Logger.InfoContext(ctx, "status.projects",
			"all", allFlag,
			"dirty", dirtyFlag,
			"clean", cleanFlag,
			"verbose", verboseFlag,
			"limit", limitFlag,
		)
		return nil
	},
}

// validateProjectsFlags rejects flag combinations that used to be resolved
// silently (--dirty winning over --clean and --all) and a negative --limit,
// which used to mean "no limit".
func validateProjectsFlags(all, dirty, clean bool, limit int) error {
	var selectors []string
	for name, set := range map[string]bool{"--all": all, "--clean": clean, "--dirty": dirty} {
		if set {
			selectors = append(selectors, name)
		}
	}
	if len(selectors) > 1 {
		sort.Strings(selectors)
		return usageErrorf("%s cannot be used together: choose one", strings.Join(selectors, " and "))
	}
	if limit < 0 {
		return usageErrorf("invalid --limit %d: must be 0 (no limit) or greater", limit)
	}
	return nil
}

// limitRepos returns at most limit repos; 0 means no limit.
func limitRepos(repos []RepoInfo, limit int) []RepoInfo {
	if limit > 0 && limit < len(repos) {
		return repos[:limit]
	}
	return repos
}

func init() {
	ProjectsCmd.Flags().BoolVar(&allFlag, "all", false,
		"List every repo, as the default does, with detailed totals (unpushed commits, changed files, CI)")
	ProjectsCmd.Flags().BoolVar(&dirtyFlag, "dirty", false, "Show only dirty repos")
	ProjectsCmd.Flags().BoolVar(&cleanFlag, "clean", false, "Show only clean repos")
	ProjectsCmd.Flags().IntVar(&limitFlag, "limit", 0, "Limit the number of projects shown (0 = no limit, show all)")
	ProjectsCmd.Flags().BoolVarP(&verboseFlag, "verbose", "v", false,
		"Show changed files (tracked and untracked) under each dirty repo")
	ProjectsCmd.Flags().BoolVar(&languagesFlag, "languages", true,
		"Show language breakdown for each repo (use --languages=false to hide)")
}

// RepoInfo contains information about a git repository
type RepoInfo struct {
	Path             string
	ModTime          time.Time
	Dirty            bool
	DirtyReasons     DirtyReason
	RemoteRepo       string                        // e.g., "aallbrig/allbctl" or "godotengine/godot"
	StatusOutput     string                        // populated when -v/--verbose is set; full `git status --untracked-files=all` output
	UncommittedFiles int                           // staged + unstaged file count (excludes untracked)
	UntrackedFiles   int                           // untracked file count
	UnpushedCommits  int                           // number of commits ahead of upstream
	CIStatus         string                        // "success", "failure", "pending", or "" (no CI detected)
	CIChecks         []CICheck                     // populated when -v/--verbose is set
	Languages        []languages.LanguageBreakdown // populated when -v/--verbose is set
}

// CICheck represents a single GitHub check run with its name and conclusion.
type CICheck struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
}

// srcDirName is how the directory holding the user's projects is shown.
const srcDirName = "~/src"

// srcRepos finds the git repositories under ~/src. problem is the one-line
// notice (see notices.go) explaining why there is nothing to show when
// repos is empty.
func srcRepos(ctx context.Context) (repos []string, problem string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Sprintf("%s: home directory unknown (%v)", srcDirName, err)
	}

	srcDir := filepath.Join(home, "src")
	if _, err := os.Stat(srcDir); os.IsNotExist(err) {
		return nil, srcDirName + ": no such directory"
	}

	repos = findGitRepos(ctx, srcDir)
	if len(repos) == 0 {
		return nil, srcDirName + ": no git repositories"
	}
	return repos, ""
}

// projectsDisplayMode maps the --dirty/--clean/--all flags to a display mode.
func projectsDisplayMode() string {
	switch {
	case dirtyFlag:
		return projectsModeDirty
	case cleanFlag:
		return projectsModeClean
	case allFlag:
		return projectsModeAll
	default:
		return projectsModeSummary
	}
}

// printProjectsSummary prints a summary of git repositories
func printProjectsSummary(ctx context.Context) {
	repos, problem := srcRepos(ctx)
	if problem != "" {
		fmt.Println(problem)
		return
	}

	// Get repos with their info
	repoInfos := getReposByModTime(ctx, repos)

	displayMode := projectsDisplayMode()
	filtered := filterRepos(repoInfos, displayMode)
	showDetails := verboseFlag || showLanguages

	if displayMode == projectsModeSummary {
		fmt.Println(buildTotalsLine(len(repos), repoInfos, verboseFlag))

		// As in the default view, --limit 0 lists every repository.
		recent := limitRepos(filtered, limitFlag)
		fmt.Printf("\n%s\n", recentHeading(len(recent), limitFlag))
		printRepoTable(recent, "  ", showDetails, true)
		return
	}

	// The summary line counts every matching repo; --limit only bounds how
	// many of them are listed.
	fmt.Println(buildSummaryLine(filtered, displayMode))
	fmt.Println()
	printRepoTable(limitRepos(filtered, limitFlag), "  ", showDetails, dirtyFlag || allFlag)
}

func countDirtyRepos(repos []RepoInfo) int {
	count := 0
	for _, repo := range repos {
		if repo.Dirty {
			count++
		}
	}
	return count
}

// projectsHeader is the totals line every listing of all repositories
// leads with: "Projects: 4 total" or "Projects: 4 total (2 dirty)".
func projectsHeader(total, dirty int) string {
	if dirty == 0 {
		return fmt.Sprintf("Projects: %d total", total)
	}
	return fmt.Sprintf("Projects: %d total (%d dirty)", total, dirty)
}

// recentHeading names the list of repositories under the totals: all of
// them when limit is 0, otherwise the shown most recently touched.
func recentHeading(shown, limit int) string {
	if limit > 0 {
		return fmt.Sprintf("Last %d recently touched:", shown)
	}
	return fmt.Sprintf("Recently touched (%d):", shown)
}

// buildTotalsLine renders the projects header and, with withFiles, adds
// the number of changed files: "Projects: 4 total (2 dirty, 7 files)".
func buildTotalsLine(total int, repos []RepoInfo, withFiles bool) string {
	dirtyCount := countDirtyRepos(repos)
	if dirtyCount > 0 && withFiles {
		return fmt.Sprintf("Projects: %d total (%d dirty, %s)", total, dirtyCount, quantity(countTotalStatusFiles(repos), "file"))
	}
	return projectsHeader(total, dirtyCount)
}

// repoTotals aggregates the figures reported on a summary line.
type repoTotals struct {
	dirty            int
	unpushedCommits  int
	uncommittedFiles int
	untrackedFiles   int
	ciFailed         int
	ciPending        int
}

func sumRepoTotals(repos []RepoInfo) repoTotals {
	var totals repoTotals
	for _, repo := range repos {
		if repo.Dirty {
			totals.dirty++
		}
		totals.unpushedCommits += repo.UnpushedCommits
		totals.uncommittedFiles += repo.UncommittedFiles
		totals.untrackedFiles += repo.UntrackedFiles
		if repo.DirtyReasons&DirtyCIFailed != 0 {
			totals.ciFailed++
		}
		if repo.DirtyReasons&DirtyCIPending != 0 {
			totals.ciPending++
		}
	}
	return totals
}

// appendTotal appends "label: n" to parts when n is positive.
func appendTotal(parts []string, label string, n int) []string {
	if n <= 0 {
		return parts
	}
	return append(parts, fmt.Sprintf("%s: %d", label, n))
}

func buildSummaryLine(repos []RepoInfo, displayMode string) string {
	totals := sumRepoTotals(repos)

	var parts []string
	switch displayMode {
	case projectsModeDirty:
		parts = []string{fmt.Sprintf("Total dirty: %d", len(repos))}
	case projectsModeClean:
		// Clean repos have nothing further to report.
		return fmt.Sprintf("Total clean: %d", len(repos))
	default: // "all": the header of the default view, then the details
		parts = []string{projectsHeader(len(repos), totals.dirty)}
	}

	parts = appendTotal(parts, "Total unpushed commits", totals.unpushedCommits)
	parts = appendTotal(parts, "Total modified files", totals.uncommittedFiles)
	parts = appendTotal(parts, "Total untracked files", totals.untrackedFiles)
	parts = appendTotal(parts, "Total CI failed", totals.ciFailed)
	parts = appendTotal(parts, "Total CI pending", totals.ciPending)
	return strings.Join(parts, "  ")
}

// projectsOverview is what the "Projects:" block is rendered from.
type projectsOverview struct {
	// Total is the number of git repositories under ~/src.
	Total int
	// Repos describes them, most recently touched first.
	Repos []RepoInfo
	// Problem says why there are none, when Total is 0.
	Problem string
}

// gatherProjects inspects the git repositories under ~/src. A cancelled ctx
// stops inspecting repositories.
func gatherProjects(ctx context.Context) projectsOverview {
	repos, problem := srcRepos(ctx)
	if len(repos) == 0 {
		return projectsOverview{Problem: problem}
	}
	return projectsOverview{Total: len(repos), Repos: getReposByModTime(ctx, repos)}
}

// formatProjectsInline renders the "Projects:" block shown by both `status`
// and `status projects`: the totals, then the limit most recently touched
// repositories (all of them when limit is 0). It is empty when there are no
// repositories.
func formatProjectsInline(overview projectsOverview, limit int) string {
	if overview.Total == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString(projectsHeader(overview.Total, countDirtyRepos(overview.Repos)) + "\n")

	shown := limitRepos(overview.Repos, limit)
	fmt.Fprintf(&b, "  %s\n", recentHeading(len(shown), limit))
	pathWidth, remoteWidth := repoColumnWidths(shown)
	for _, repo := range shown {
		b.WriteString("    " + formatRepoRow(repo, pathWidth, remoteWidth, true) + "\n")
	}
	return b.String()
}

// gitRepoSearchBudget caps how long repository discovery may take.
const gitRepoSearchBudget = 10 * time.Second

// findGitRepos finds git repositories under rootDir. The search is bounded
// (see fsscan.FindGitRepos): it does not descend into repositories and
// stops at a depth and time limit rather than crawling the whole tree.
func findGitRepos(ctx context.Context, rootDir string) []string {
	ctx, cancel := context.WithTimeout(ctx, gitRepoSearchBudget)
	defer cancel()

	repos, _ := fsscan.FindGitRepos(ctx, rootDir, fsscan.Options{})
	if repos == nil {
		return []string{}
	}
	return repos
}

// git runs a git subcommand inside repoPath and returns its standard output.
func git(ctx context.Context, repoPath string, args ...string) ([]byte, error) {
	return proc.Output(ctx, gitBinary, append([]string{"-C", repoPath}, args...)...)
}

// gitSucceeds reports whether a git subcommand exits zero inside repoPath.
func gitSucceeds(ctx context.Context, repoPath string, args ...string) bool {
	_, err := git(ctx, repoPath, args...)
	return err == nil
}

// gitHasOutput reports whether a git subcommand succeeds and prints
// anything but whitespace.
func gitHasOutput(ctx context.Context, repoPath string, args ...string) bool {
	output, err := git(ctx, repoPath, args...)
	return err == nil && len(strings.TrimSpace(string(output))) > 0
}

// getDirtyReasons returns a bitmask describing why a repo is dirty
func getDirtyReasons(ctx context.Context, repoPath string) DirtyReason {
	var reasons DirtyReason

	if gitHasOutput(ctx, repoPath, "status", "--porcelain") {
		reasons |= DirtyUncommittedChanges
	}

	// If repo has no commits yet, upstream checks don't apply
	if !gitSucceeds(ctx, repoPath, "rev-parse", "HEAD") {
		return reasons
	}

	// Check whether the current branch has an upstream tracking branch
	if !gitSucceeds(ctx, repoPath, "rev-parse", "--abbrev-ref", "@{u}") {
		return reasons | DirtyNoUpstream
	}

	// Has upstream — check for unpushed commits
	if gitHasOutput(ctx, repoPath, "log", "@{u}..HEAD", "--oneline") {
		reasons |= DirtyUnpushedCommits
	}

	return reasons
}

// countUnpushedCommits returns the number of commits ahead of upstream.
func countUnpushedCommits(ctx context.Context, repoPath string) int {
	output, err := git(ctx, repoPath, "log", "@{u}..HEAD", "--oneline")
	if err != nil {
		return 0
	}
	return countNonEmptyLines(strings.Split(string(output), "\n"))
}

// parseCICheckRuns derives a CI status string from a slice of check-run conclusions.
// conclusions should contain the conclusion field value for each non-skipped check run,
// with nil/empty string representing an in-progress or queued run.
// Returns "failure", "pending", "success", or "" (no runs).
func parseCICheckRuns(conclusions []string) string {
	if len(conclusions) == 0 {
		return ""
	}
	hasPending := false
	for _, c := range conclusions {
		switch c {
		case ciFailure, "timed_out", "cancelled":
			return ciFailure
		case "", "in_progress", "queued", "waiting", "action_required":
			hasPending = true
		}
	}
	if hasPending {
		return ciPending
	}
	return ciSuccess
}

// getRemoteCIStatus queries GitHub check-runs for the repo's current branch HEAD.
// Returns aggregate status ("success", "failure", "pending", or "") and individual checks.
func getRemoteCIStatus(ctx context.Context, repoPath, remoteRepo string) (string, []CICheck) {
	if remoteRepo == "" {
		return "", nil
	}
	branch, err := git(ctx, repoPath, "branch", "--show-current")
	if err != nil || strings.TrimSpace(string(branch)) == "" {
		return "", nil
	}
	ref := strings.TrimSpace(string(branch))

	out, err := proc.Output(ctx, "gh", "api",
		fmt.Sprintf("repos/%s/commits/%s/check-runs", remoteRepo, ref),
		"--jq", `[.check_runs[] | select(.conclusion != "skipped") | {name: .name, conclusion: (.conclusion // "")}]`,
	)
	if err != nil {
		return "", nil
	}

	var checks []CICheck
	if err := json.Unmarshal(out, &checks); err != nil || len(checks) == 0 {
		return "", nil
	}

	conclusions := make([]string, len(checks))
	for i, c := range checks {
		conclusions[i] = c.Conclusion
	}
	return parseCICheckRuns(conclusions), checks
}

// filterStatusLines removes noise from git status output for display:
// strips hint/noise lines and any trailing blank lines.
func filterStatusLines(lines []string) []string {
	noisePatterns := []string{
		"nothing to commit",
		`(use "git push"`,
		`(use "git add`,
		`(use "git restore`,
		"no changes added to commit",
	}
	var filtered []string
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		noise := false
		for _, pattern := range noisePatterns {
			if strings.Contains(line, pattern) {
				noise = true
				break
			}
		}
		if !noise {
			filtered = append(filtered, line)
		}
	}
	// Strip trailing blank lines
	for len(filtered) > 0 && strings.TrimSpace(filtered[len(filtered)-1]) == "" {
		filtered = filtered[:len(filtered)-1]
	}
	return filtered
}

func getGitStatusOutput(ctx context.Context, repoPath string) string {
	output, err := git(ctx, repoPath, "status", "--untracked-files=all")
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(output), "\n")
}

// countStatusFiles counts file entries in human-readable git status output.
// File entries are tab-indented lines (e.g., "\tmodified:   foo.go" or "\tfoo.go").
func countStatusFiles(statusOutput string) int {
	count := 0
	for line := range strings.SplitSeq(statusOutput, "\n") {
		if strings.HasPrefix(line, "\t") {
			count++
		}
	}
	return count
}

// countTotalStatusFiles returns the total file count across all repos
func countTotalStatusFiles(repos []RepoInfo) int {
	total := 0
	for _, repo := range repos {
		total += countStatusFiles(repo.StatusOutput)
	}
	return total
}

// countPorcelainFiles runs `git status --porcelain` and returns the count
// of staged/unstaged files and the count of untracked files.
func countPorcelainFiles(ctx context.Context, repoPath string) (uncommitted, untracked int) {
	output, err := git(ctx, repoPath, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return 0, 0
	}
	return parsePorcelainStatus(string(output))
}

// parsePorcelainStatus counts the entries of `git status --porcelain`
// output: "??" lines are untracked files, everything else is a staged or
// unstaged change.
func parsePorcelainStatus(output string) (uncommitted, untracked int) {
	for line := range strings.SplitSeq(strings.TrimRight(output, "\n"), "\n") {
		if len(line) < 2 {
			continue
		}
		if strings.HasPrefix(line, "??") {
			untracked++
		} else {
			uncommitted++
		}
	}
	return uncommitted, untracked
}

// getReposByModTime gets repository info sorted by modification time (most recent first)
func getReposByModTime(ctx context.Context, repos []string) []RepoInfo {
	repoInfos := make([]RepoInfo, len(repos))
	valid := make([]bool, len(repos))

	var wg sync.WaitGroup
	for i, repo := range repos {
		wg.Go(func() {
			repoInfos[i], valid[i] = inspectRepo(ctx, repo)
		})
	}
	wg.Wait()

	// Collect valid entries (repos where os.Stat succeeded)
	var result []RepoInfo
	for i, ok := range valid {
		if ok {
			result = append(result, repoInfos[i])
		}
	}

	// Sort by modification time (most recent first)
	sort.Slice(result, func(i, j int) bool {
		return result[i].ModTime.After(result[j].ModTime)
	})

	return result
}

// inspectRepo gathers everything displayed about one repository. ok is
// false when the repository directory can no longer be read.
func inspectRepo(ctx context.Context, repo string) (info RepoInfo, ok bool) {
	stat, err := os.Stat(repo)
	if err != nil {
		return RepoInfo{}, false
	}

	reasons := getDirtyReasons(ctx, repo)
	info = RepoInfo{
		Path:         repo,
		ModTime:      stat.ModTime(),
		Dirty:        reasons != 0,
		DirtyReasons: reasons,
		RemoteRepo:   getRemoteRepo(ctx, repo),
	}
	if reasons != 0 {
		addLocalChanges(ctx, &info)
	}

	ciStatus, ciChecks := getRemoteCIStatus(ctx, repo, info.RemoteRepo)
	if verboseFlag {
		info.CIChecks = ciChecks
	}
	applyCIStatus(&info, ciStatus)

	if showLanguages {
		info.Languages = getRepoLanguages(ctx, repo)
	}
	return info, true
}

// addLocalChanges fills in the file and commit counts of a dirty repo.
func addLocalChanges(ctx context.Context, info *RepoInfo) {
	info.UncommittedFiles, info.UntrackedFiles = countPorcelainFiles(ctx, info.Path)
	if info.DirtyReasons&DirtyUnpushedCommits != 0 {
		info.UnpushedCommits = countUnpushedCommits(ctx, info.Path)
	}
	if verboseFlag {
		info.StatusOutput = getGitStatusOutput(ctx, info.Path)
	}
}

// applyCIStatus records the aggregate CI status; failed or still-running
// CI makes the repo dirty.
func applyCIStatus(info *RepoInfo, ciStatus string) {
	info.CIStatus = ciStatus
	switch ciStatus {
	case ciFailure:
		info.DirtyReasons |= DirtyCIFailed
		info.Dirty = true
	case ciPending:
		info.DirtyReasons |= DirtyCIPending
		info.Dirty = true
	}
}

// formatRepoPath formats a repository path for display
func formatRepoPath(path string, dirty bool) string {
	home, err := os.UserHomeDir()
	if err == nil {
		path = strings.Replace(path, home, "~", 1)
	}

	// Normalize to forward slashes for consistent cross-platform display
	path = filepath.ToSlash(path)

	if dirty {
		return path + "*"
	}
	return path
}

// filterRepos filters repositories based on the display mode
func filterRepos(repos []RepoInfo, mode string) []RepoInfo {
	switch mode {
	case projectsModeDirty:
		var filtered []RepoInfo
		for _, repo := range repos {
			if repo.Dirty {
				filtered = append(filtered, repo)
			}
		}
		return filtered
	case projectsModeClean:
		var filtered []RepoInfo
		for _, repo := range repos {
			if !repo.Dirty {
				filtered = append(filtered, repo)
			}
		}
		return filtered
	default:
		return repos
	}
}

// getRemoteRepo gets the remote repository (user/repo) from git remote origin
func getRemoteRepo(ctx context.Context, repoPath string) string {
	output, err := git(ctx, repoPath, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}

	url := strings.TrimSpace(string(output))
	return parseRemoteRepo(url)
}

// parseRemoteRepo parses a git remote URL to extract user/repo
func parseRemoteRepo(url string) string {
	if url == "" {
		return ""
	}

	// Remove .git suffix if present
	url = strings.TrimSuffix(url, ".git")

	// Handle different URL formats:
	// - https://github.com/user/repo
	// - git@github.com:user/repo
	// - https://gitlab.com/user/repo
	// - git@gitlab.com:user/repo

	// For SSH format (git@...)
	if strings.HasPrefix(url, "git@") {
		// Split by : to get the path part
		parts := strings.SplitN(url, ":", 2)
		if len(parts) == 2 {
			path := parts[1]
			// Extract user/repo from path
			pathParts := strings.Split(path, "/")
			if len(pathParts) >= 2 {
				return strings.Join(pathParts[len(pathParts)-2:], "/")
			}
		}
	}

	// For HTTPS format
	if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
		// Remove protocol
		url = strings.TrimPrefix(url, "https://")
		url = strings.TrimPrefix(url, "http://")
		// Split by / and get last two parts
		parts := strings.Split(url, "/")
		if len(parts) >= 2 {
			return strings.Join(parts[len(parts)-2:], "/")
		}
	}

	return ""
}

// printRepoTable prints repositories in a table format with aligned columns
func printRepoTable(repos []RepoInfo, indent string, showFiles bool, showReasons bool) {
	pathWidth, remoteWidth := repoColumnWidths(repos)

	for _, repo := range repos {
		fmt.Println(indent + formatRepoRow(repo, pathWidth, remoteWidth, showReasons))

		if !showFiles {
			continue
		}
		details := verboseDetailLines(repo)
		for _, d := range details {
			fmt.Printf("%s    %s\n", indent, d)
		}
		if len(details) > 0 {
			fmt.Println()
		}
	}
}

// repoColumnWidths returns the widths of the path and remote columns
// needed to align every row.
func repoColumnWidths(repos []RepoInfo) (pathWidth, remoteWidth int) {
	for _, repo := range repos {
		pathWidth = max(pathWidth, len(formatRepoPath(repo.Path, repo.Dirty)))
		remoteWidth = max(remoteWidth, len(repo.RemoteRepo))
	}
	return pathWidth, remoteWidth
}

// formatRepoRow renders one table row: path, remote, last-modified time,
// then the dirty reasons (when showReasons) and a tick for green CI.
func formatRepoRow(repo RepoInfo, pathWidth, remoteWidth int, showReasons bool) string {
	remote := repo.RemoteRepo
	if remote == "" {
		remote = "-"
	}

	line := fmt.Sprintf("%-*s  %-*s  %s",
		pathWidth, formatRepoPath(repo.Path, repo.Dirty),
		remoteWidth, remote,
		repo.ModTime.Format(repoTimeLayout))
	if showReasons && repo.Dirty {
		line += "  " + repo.DirtyReasons.String()
	}
	if repo.CIStatus == ciSuccess {
		line += "  ✓"
	}
	return line
}

// verboseDetailLines builds the verbose sub-lines for a single repo.
// The returned lines are raw content (no leading indent); the caller
// controls indentation and output destination, making it easy to
// rearrange or reformat presentation without touching data logic.
func verboseDetailLines(repo RepoInfo) []string {
	var lines []string

	if len(repo.Languages) > 0 {
		lines = append(lines, "Languages: "+languages.FormatBreakdown(repo.Languages))
	}

	for _, check := range repo.CIChecks {
		icon := "✓"
		switch check.Conclusion {
		case ciFailure, "timed_out", "cancelled":
			icon = "✗"
		case "":
			icon = "…"
		}
		lines = append(lines, icon+" "+check.Name)
	}

	if repo.StatusOutput != "" {
		lines = append(lines, filterStatusLines(strings.Split(repo.StatusOutput, "\n"))...)
	}

	return lines
}

// langCache is lazily initialized for caching language detection results.
var langCache *cache.FileCache
var langCacheOnce sync.Once

// getLangCache returns the shared language cache, initializing it on first use.
func getLangCache() *cache.FileCache {
	langCacheOnce.Do(func() {
		c, err := cache.NewFileCache("allbctl", "languages")
		if err == nil {
			langCache = c
		}
	})
	return langCache
}

// getRepoLanguages detects languages for a repository, using a file-based
// cache keyed by the HEAD commit SHA to avoid redundant analysis.
func getRepoLanguages(ctx context.Context, repoPath string) []languages.LanguageBreakdown {
	commit, err := languages.GetHeadCommit(ctx, repoPath)
	if err != nil {
		return nil
	}

	// Try cache first
	if c := getLangCache(); c != nil {
		if raw, ok := c.Get(repoPath, commit); ok {
			var cached []languages.LanguageBreakdown
			if json.Unmarshal(raw, &cached) == nil {
				return cached
			}
		}
	}

	// Cache miss — detect languages
	breakdown, err := languages.DetectLanguages(ctx, repoPath)
	if err != nil {
		return nil
	}

	// Store in cache
	if c := getLangCache(); c != nil {
		if err := c.Set(repoPath, commit, breakdown); err != nil {
			// The cache only saves time; the result is still good.
			telemetry.Logger.DebugContext(ctx, "projects.language-cache.write-failed",
				"repo", repoPath,
				"error", err.Error(),
			)
		}
	}

	return breakdown
}
