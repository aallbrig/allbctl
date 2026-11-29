package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// sampleCIBatchResponse is what GitHub's GraphQL API answers (and gh
// prints, exiting 1 because of the error in it) for five branches:
//
//	r0  two check suites: one with a passed, a skipped and a running check
//	    run, one (a second workflow that also has a "build") with a check
//	    run that timed out; and a suite without check runs
//	r1  a repository GitHub does not know
//	r2  a branch the repository does not have
//	r3  a commit without check suites
//	r4  not answered
const sampleCIBatchResponse = `{"data":{
"r0":{"ref":{"target":{"checkSuites":{"nodes":[
 {"checkRuns":{"nodes":[
  {"databaseId":101,"name":"build","conclusion":"SUCCESS","detailsUrl":"https://example.test/runs/private-run-id"},
  {"databaseId":102,"name":"deploy","conclusion":"SKIPPED"},
  {"databaseId":104,"name":"e2e","conclusion":null}]}},
 {"checkRuns":{"nodes":[]}},
 {"checkRuns":{"nodes":[
  {"databaseId":103,"name":"build","conclusion":"TIMED_OUT"}]}}
]}}}},
"r1":null,
"r2":{"ref":null},
"r3":{"ref":{"target":{"checkSuites":{"nodes":[]}}}},
"r4":null
},"errors":[{"type":"NOT_FOUND","path":["r1"],"locations":[{"line":3,"column":1}],
 "message":"Could not resolve to a Repository with the name 'dev/gone'."}]}`

func sampleCIBranches() []ciBranch {
	return []ciBranch{
		{Repo: "dev/app", Branch: "main"},
		{Repo: "dev/gone", Branch: "main"},
		{Repo: "dev/app", Branch: "local-only"},
		{Repo: "dev/docs", Branch: "main"},
		{Repo: "dev/unanswered", Branch: "main"},
	}
}

func TestParseCIBatchResponse(t *testing.T) {
	branches := sampleCIBranches()
	answers, err := parseCIBatchResponse([]byte(sampleCIBatchResponse), branches)
	if err != nil {
		t.Fatalf("parseCIBatchResponse() error: %v", err)
	}

	// What the one-repository look-up returns for the same commit: every
	// check run that was not skipped, also two of the same name, newest
	// first, with the conclusion in lower case.
	wantChecks := []CICheck{
		{Name: "e2e", Conclusion: ""},
		{Name: "build", Conclusion: "timed_out"},
		{Name: "build", Conclusion: "success"},
	}
	if got := answers[branches[0]]; got.err != nil || !slices.Equal(got.checks, wantChecks) {
		t.Errorf("checks of %v = %+v, %v; want %+v", branches[0], got.checks, got.err, wantChecks)
	}
	if got := summarizeChecks(answers[branches[0]].checks).Status; got != ciFailure {
		t.Errorf("status of %v = %q, want failure (a check timed out)", branches[0], got)
	}

	if got := answers[branches[1]]; !errors.Is(got.err, errCIRepositoryNotFound) {
		t.Errorf("an unknown repository: %+v, want errCIRepositoryNotFound", got)
	}
	if got := answers[branches[2]]; !errors.Is(got.err, errCIBranchNotFound) {
		t.Errorf("a branch GitHub does not have: %+v, want errCIBranchNotFound", got)
	}
	if got, answered := answers[branches[3]]; !answered || got.err != nil || len(got.checks) != 0 {
		t.Errorf("a commit without check suites: %+v (answered %v), want an empty answer", got, answered)
	}
	if got, answered := answers[branches[4]]; answered {
		t.Errorf("a branch the response says nothing about was answered: %+v", got)
	}
}

func TestParseCIBatchResponse_ReadsAsManyCheckRunsAsTheLookUpForOneRepository(t *testing.T) {
	// 120 check runs in three suites; number 1 is the oldest.
	suites := make([]string, 0, 3)
	for suite := range 3 {
		runs := make([]string, 0, 40)
		for i := range 40 {
			id := suite*40 + i + 1
			runs = append(runs, fmt.Sprintf(`{"databaseId":%d,"name":"check-%03d","conclusion":"SUCCESS"}`, id, id))
		}
		suites = append(suites, `{"checkRuns":{"nodes":[`+strings.Join(runs, ",")+`]}}`)
	}
	response := `{"data":{"r0":{"ref":{"target":{"checkSuites":{"nodes":[` + strings.Join(suites, ",") + `]}}}}}}`
	branch := ciBranch{Repo: "dev/app", Branch: "main"}

	answers, err := parseCIBatchResponse([]byte(response), []ciBranch{branch})
	if err != nil {
		t.Fatalf("parseCIBatchResponse() error: %v", err)
	}
	checks := answers[branch].checks
	if len(checks) != ciCheckRunsPerPage || checks[0].Name != "check-120" || checks[len(checks)-1].Name != "check-021" {
		t.Errorf("%d checks from %q to %q; want the %d newest, check-120 to check-021",
			len(checks), checks[0].Name, checks[len(checks)-1].Name, ciCheckRunsPerPage)
	}
}

func TestParseCIBatchResponse_WithoutData(t *testing.T) {
	for _, response := range []string{
		``, `not json`, `{}`, `{"data":null,"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`,
		`{"message":"Bad credentials","status":"401"}`,
	} {
		if answers, err := parseCIBatchResponse([]byte(response), sampleCIBranches()); err == nil {
			t.Errorf("parseCIBatchResponse(%q) = %v, want an error", response, answers)
		}
	}
}

func TestBuildCIBatchQuery(t *testing.T) {
	document, ok := buildCIBatchQuery([]ciBranch{
		{Repo: "dev/app", Branch: "main"},
		{Repo: "dev/docs", Branch: `feature/"quoted"`},
	})
	if !ok {
		t.Fatal("buildCIBatchQuery() refused two owner/name repositories")
	}
	for _, want := range []string{
		`r0: repository(owner: "dev", name: "app") { ref(qualifiedName: "refs/heads/main") {`,
		`r1: repository(owner: "dev", name: "docs") { ref(qualifiedName: "refs/heads/feature/\"quoted\"") {`,
		"checkSuites(first: 100) { nodes { checkRuns(first: 50, filterBy: {checkType: LATEST}) { nodes { databaseId name conclusion } } } }",
	} {
		if !strings.Contains(document, want) {
			t.Errorf("the query lacks %s:\n%s", want, document)
		}
	}

	for _, repo := range []string{"", "app", "/app", "dev/", "group/sub/app"} {
		if _, ok := buildCIBatchQuery([]ciBranch{{Repo: repo, Branch: "main"}}); ok {
			t.Errorf("buildCIBatchQuery() accepted the repository %q", repo)
		}
	}
}

// fakeGitHubCLI puts a gh on PATH that logs "api graphql" or "api
// repos/..." per call. It answers a GraphQL query with graphQL (exiting
// with graphQLExit) and any other call with one passing check run.
func fakeGitHubCLI(t *testing.T, graphQL string, graphQLExit int) (logFile string) {
	t.Helper()
	if runtime.GOOS == goosWindows {
		t.Skip("the fake gh is a shell script")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	logFile = filepath.Join(dir, "calls.log")
	response := filepath.Join(dir, "graphql.json")
	writeTestFile(t, response, graphQL)
	fakeExecutable(t, dir, githubCLI, "#!/bin/sh\n"+
		"echo \"$1 $2\" >> '"+logFile+"'\n"+
		"case \"$2\" in\n"+
		"graphql) cat '"+response+"'; exit "+strconv.Itoa(graphQLExit)+" ;;\n"+
		"*) echo '[{\"name\":\"build\",\"conclusion\":\"success\",\"details_url\":\"https://example.test/runs/private-run-id\"}]' ;;\n"+
		"esac\n")
	return logFile
}

// passingBatchResponse answers n branches, each with one passing check.
func passingBatchResponse(n int) string {
	entries := make([]string, 0, n)
	for i := range n {
		entries = append(entries, fmt.Sprintf(`%q:{"ref":{"target":{"checkSuites":{"nodes":[{"checkRuns":{"nodes":[`+
			`{"name":"build","conclusion":"SUCCESS","detailsUrl":"https://example.test/runs/private-run-id"}]}}]}}}}`,
			ciBatchAlias(i)))
	}
	return `{"data":{` + strings.Join(entries, ",") + `}}`
}

// inspectedRepos are n repositories on main, each with a remote of its own.
func inspectedRepos(n int) []inspectedRepo {
	repos := make([]inspectedRepo, 0, n)
	for i := range n {
		repos = append(repos, inspectedRepo{
			ok:    true,
			info:  RepoInfo{Path: fmt.Sprintf("/home/dev/src/repo-%02d", i), RemoteRepo: fmt.Sprintf("dev/repo-%02d", i)},
			state: repoState{HasCommits: true, Head: "1111111", Branch: "main"},
		})
	}
	return repos
}

// ciStatuses looks the CI status of repos up the way inspectRepos does.
func ciStatuses(ctx context.Context, lookup *ciLookup, repos []inspectedRepo) []ciAnswer {
	lookup.prefetch(ctx, repos)
	return mapConcurrently(ctx, ciWorkers, repos, func(ctx context.Context, repo inspectedRepo) ciAnswer {
		status, checks := lookup.status(ctx, repo.info.RemoteRepo, repo.state.Branch, repo.state.Head)
		return ciAnswer{Status: status, Checks: checks}
	})
}

func assertAllPassed(t *testing.T, statuses []ciAnswer) {
	t.Helper()
	want := []CICheck{{Name: "build", Conclusion: ciSuccess}}
	for i, status := range statuses {
		if status.Status != ciSuccess || !slices.Equal(status.Checks, want) {
			t.Errorf("repository %d: %+v, want success with the build check", i, status)
		}
	}
}

func readLog(t *testing.T, file string) []string {
	t.Helper()
	content, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(content)), "\n")
}

func TestCILookup_AsksAboutABatchOfRepositoriesWithOneProcess(t *testing.T) {
	const repositories = ciBatchSize
	logs := captureDebugLogs(t)
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	logFile := fakeGitHubCLI(t, passingBatchResponse(repositories), 0)
	repos := inspectedRepos(repositories)

	assertAllPassed(t, ciStatuses(t.Context(), newCILookup(), repos))
	if calls := readLog(t, logFile); !slices.Equal(calls, []string{"api graphql"}) {
		t.Fatalf("gh was run %d times for %d repositories, want one GraphQL query: %v", len(calls), repositories, calls)
	}
	if got := strings.Count(logs.String(), answerCacheMissMessage); got != repositories {
		t.Errorf("the debug log has %d cache misses, want one per repository (%d)", got, repositories)
	}

	// Of the response only what is printed is kept.
	for _, content := range cacheFileContents(t, dir) {
		for _, leaked := range []string{"private-run-id", "detailsUrl"} {
			if strings.Contains(content, leaked) {
				t.Errorf("a cache entry holds %q:\n%s", leaked, content)
			}
		}
	}

	// The next run of allbctl is served from the cache: no process at all.
	updateAnswers = answerCacheIn(dir, clock, false)
	assertAllPassed(t, ciStatuses(t.Context(), newCILookup(), repos))
	if calls := readLog(t, logFile); len(calls) != 1 {
		t.Errorf("gh was run %d times after a second run, want still once: %v", len(calls), calls)
	}

	// One branch got a new commit: only that one is asked about.
	updateAnswers = answerCacheIn(dir, clock, false)
	repos[7].state.Head = "2222222"
	writeTestFile(t, filepath.Join(filepath.Dir(logFile), "graphql.json"), passingBatchResponse(1))
	assertAllPassed(t, ciStatuses(t.Context(), newCILookup(), repos))
	if calls := readLog(t, logFile); len(calls) != 2 {
		t.Errorf("gh was run %d times after one new commit, want 2: %v", len(calls), calls)
	}

	// --refresh asks about all of them again, in one request.
	updateAnswers = answerCacheIn(dir, clock, true)
	writeTestFile(t, filepath.Join(filepath.Dir(logFile), "graphql.json"), passingBatchResponse(repositories))
	assertAllPassed(t, ciStatuses(t.Context(), newCILookup(), repos))
	if calls := readLog(t, logFile); len(calls) != 3 {
		t.Errorf("gh was run %d times after --refresh, want 3: %v", len(calls), calls)
	}
}

func TestCILookup_SplitsManyRepositoriesIntoBatches(t *testing.T) {
	useUpdateAnswers(t, newTestClock())
	var batches, asked atomic.Int32
	lookup := &ciLookup{
		available: func() bool { return true },
		query: func(context.Context, string, string) ([]CICheck, error) {
			return nil, errors.New("asked about one repository")
		},
		batch: func(_ context.Context, branches []ciBranch) (map[ciBranch]ciBranchAnswer, error) {
			batches.Add(1)
			asked.Add(int32(min(len(branches), ciBatchSize+1)))
			if len(branches) > ciBatchSize {
				return nil, fmt.Errorf("a batch of %d", len(branches))
			}
			answers := make(map[ciBranch]ciBranchAnswer, len(branches))
			for _, branch := range branches {
				answers[branch] = ciBranchAnswer{checks: []CICheck{{Name: "build", Conclusion: ciSuccess}}}
			}
			return answers, nil
		},
	}

	const repositories = 2*ciBatchSize + ciBatchSize/2
	assertAllPassed(t, ciStatuses(t.Context(), lookup, inspectedRepos(repositories)))
	if batches.Load() != 3 || asked.Load() != repositories {
		t.Errorf("%d repositories were asked about in %d batches covering %d, want 3 covering all",
			repositories, batches.Load(), asked.Load())
	}
}

func TestCILookup_FallsBackToOneCallPerRepositoryWhenTheBatchFails(t *testing.T) {
	const repositories = 6
	tests := []struct {
		name     string
		response string
		exit     int
	}{
		{"gh fails without a response", "", 1},
		{"the API refuses the query", `{"data":null,"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`, 1},
		{"a response that is not JSON", "<html>502 Bad Gateway</html>", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureDebugLogs(t)
			useUpdateAnswers(t, newTestClock())
			logFile := fakeGitHubCLI(t, tt.response, tt.exit)

			assertAllPassed(t, ciStatuses(t.Context(), newCILookup(), inspectedRepos(repositories)))

			calls := readLog(t, logFile)
			slices.Sort(calls)
			perRepository := "api repos/dev/repo-00/commits/main/check-runs"
			if len(calls) != repositories+1 || calls[0] != "api graphql" || !strings.HasPrefix(calls[1], perRepository) {
				t.Errorf("gh calls = %v, want one GraphQL query and then one call per repository", calls)
			}
			if !strings.Contains(logs.String(), ciBatchFailedMessage) {
				t.Errorf("the debug log does not say that the batch failed:\n%s", logs.String())
			}
		})
	}
}

func TestCILookup_AsksOnItsOwnAboutWhatTheBatchLeftOut(t *testing.T) {
	useUpdateAnswers(t, newTestClock())
	// r0 answered, r1 unknown to GitHub, r2 null without an explanation.
	logFile := fakeGitHubCLI(t, `{"data":{`+
		`"r0":{"ref":{"target":{"checkSuites":{"nodes":[{"checkRuns":{"nodes":[{"name":"build","conclusion":"SUCCESS"}]}}]}}}},`+
		`"r1":null,"r2":null},`+
		`"errors":[{"type":"NOT_FOUND","path":["r1"],"message":"Could not resolve to a Repository with the name 'dev/repo-01'."}]}`, 1)

	statuses := ciStatuses(t.Context(), newCILookup(), inspectedRepos(3))
	if statuses[0].Status != ciSuccess || statuses[1].Status != "" || statuses[2].Status != ciSuccess {
		t.Errorf("statuses = %+v; want success, nothing (not on GitHub), success (asked on its own)", statuses)
	}
	calls := readLog(t, logFile)
	slices.Sort(calls)
	if want := []string{"api graphql", "api repos/dev/repo-02/commits/main/check-runs?per_page=100"}; !slices.Equal(calls, want) {
		t.Errorf("gh calls = %v, want %v", calls, want)
	}
}

func TestCILookup_WhenEveryBatchTimesOutNothingMoreIsAsked(t *testing.T) {
	useUpdateAnswers(t, newTestClock())
	github := &fakeGitHub{checks: map[string][]CICheck{}}
	lookup := github.lookup()
	lookup.batch = func(context.Context, []ciBranch) (map[ciBranch]ciBranchAnswer, error) {
		return nil, fmt.Errorf("gh: %w", proc.ErrTimeout)
	}

	for i, status := range ciStatuses(t.Context(), lookup, inspectedRepos(2*ciBatchSize)) {
		if status.Status != "" {
			t.Errorf("repository %d: status %q, want nothing without a network", i, status.Status)
		}
	}
	if github.timesAsked() != 0 {
		t.Errorf("GitHub was asked about %d repositories one by one after every batch timed out, want none", github.timesAsked())
	}
}

func TestCILookup_ABatchThatTimesOutWhileAnotherAnswersIsAskedPerRepository(t *testing.T) {
	useUpdateAnswers(t, newTestClock())
	passed := []CICheck{{Name: "build", Conclusion: ciSuccess}}
	repos := inspectedRepos(2 * ciBatchSize)
	github := &fakeGitHub{checks: map[string][]CICheck{}}
	for _, repo := range repos {
		github.checks[repo.info.RemoteRepo] = passed
	}
	lookup := github.lookup()
	// The batch with the first repository in it stalls; the other answers.
	lookup.batch = func(_ context.Context, branches []ciBranch) (map[ciBranch]ciBranchAnswer, error) {
		answers := make(map[ciBranch]ciBranchAnswer, len(branches))
		for _, branch := range branches {
			if branch.Repo == repos[0].info.RemoteRepo {
				return nil, fmt.Errorf("gh: %w", proc.ErrTimeout)
			}
			answers[branch] = ciBranchAnswer{checks: passed}
		}
		return answers, nil
	}

	assertAllPassed(t, ciStatuses(t.Context(), lookup, repos))
	if github.timesAsked() != ciBatchSize {
		t.Errorf("GitHub was asked about %d repositories one by one, want the %d of the batch that timed out",
			github.timesAsked(), ciBatchSize)
	}
}

func TestCIBatchTimeout_IsShorterThanALookUpForOneRepository(t *testing.T) {
	if ciBatchTimeout > ciLookupTimeout {
		t.Errorf("a batch may take %v, longer than the look-up it replaces (%v)", ciBatchTimeout, ciLookupTimeout)
	}
	if nodes := ciBatchSize * ciBatchSuites * ciBatchRuns; nodes > 500_000 {
		t.Errorf("a batch selects up to %d nodes, more than the 500,000 GitHub allows", nodes)
	}
}

func TestCILookup_ABatchStoresWhatALookUpForOneRepositoryStores(t *testing.T) {
	checks := []CICheck{{Name: "build", Conclusion: ciSuccess}, {Name: "deploy", Conclusion: ""}}
	repo := inspectedRepos(1)
	branch := ciBranch{Repo: repo[0].info.RemoteRepo, Branch: repo[0].state.Branch}

	single := &ciLookup{
		available: func() bool { return true },
		query:     func(context.Context, string, string) ([]CICheck, error) { return checks, nil },
	}
	batched := &ciLookup{
		available: func() bool { return true },
		query: func(context.Context, string, string) ([]CICheck, error) {
			return nil, errors.New("asked about one repository")
		},
		batch: func(context.Context, []ciBranch) (map[ciBranch]ciBranchAnswer, error) {
			return map[ciBranch]ciBranchAnswer{branch: {checks: checks}}, nil
		},
	}

	stored := make([]string, 0, 2)
	for _, lookup := range []*ciLookup{single, batched} {
		dir := useUpdateAnswers(t, newTestClock())
		if got := ciStatuses(t.Context(), lookup, repo); got[0].Status != ciPending || !slices.Equal(got[0].Checks, checks) {
			t.Fatalf("status = %+v, want pending with both checks", got[0])
		}
		entries := cacheFileContents(t, dir)
		if len(entries) != 1 {
			t.Fatalf("the cache holds %d entries, want 1", len(entries))
		}
		stored = append(stored, entries[0])
	}
	if stored[0] != stored[1] {
		t.Errorf("the cache entries differ:\n--- one repository\n%s\n--- batch\n%s", stored[0], stored[1])
	}
}

func TestCILookup_DoesNotBatchWithoutTheCLIOrARemote(t *testing.T) {
	useUpdateAnswers(t, newTestClock())
	var batches atomic.Int32
	lookup := &ciLookup{
		available: func() bool { return false },
		query:     func(context.Context, string, string) ([]CICheck, error) { return nil, nil },
		batch: func(context.Context, []ciBranch) (map[ciBranch]ciBranchAnswer, error) {
			batches.Add(1)
			return map[ciBranch]ciBranchAnswer{}, nil
		},
	}
	lookup.prefetch(t.Context(), inspectedRepos(3))

	lookup.available = func() bool { return true }
	lookup.prefetch(t.Context(), []inspectedRepo{
		{ok: false, info: RepoInfo{RemoteRepo: "dev/unreadable"}, state: repoState{Branch: "main"}},
		{ok: true, info: RepoInfo{RemoteRepo: ""}, state: repoState{Branch: "main"}},
		{ok: true, info: RepoInfo{RemoteRepo: "dev/detached"}, state: repoState{Branch: ""}},
	})
	if batches.Load() != 0 {
		t.Errorf("%d batches were sent with nothing to ask about, want none", batches.Load())
	}
}
