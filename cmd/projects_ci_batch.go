package cmd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/aallbrig/allbctl/pkg/proc"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// One `gh api` process per repository was the larger part of what a run
// with nothing cached started. GitHub's GraphQL API answers for many
// repositories in one request, so the branches whose CI status is not in
// the cache are asked about together, ciBatchSize at a time. What comes
// back is put into the same cache entries, one per branch, as the answers
// of the one-repository look-up, which remains the fallback for whatever a
// batch did not answer.
const (
	// ciBatchSize is how many branches one GraphQL request asks about.
	// GitHub takes roughly 0.4 seconds per request plus 0.08 per
	// repository in it: one request for fifty repositories is one process
	// and four seconds, where fifty one-repository requests at once took a
	// second and a half. Ten per request, the requests side by side, is a
	// tenth of the processes in about the same time.
	ciBatchSize = 10
	// ciBatchSuites and ciBatchRuns are how many check suites of one
	// commit, and check runs of one suite, are read. A request may select
	// at most 500,000 nodes: ciBatchSize * ciBatchSuites * ciBatchRuns
	// stays below that.
	ciBatchSuites = 100
	ciBatchRuns   = 50
	// ciBatchTimeout bounds one batch: about twice what one takes. Now
	// and then the GraphQL API leaves a request unanswered for ten seconds
	// that it otherwise answers at once; such a batch is given up on and
	// its repositories are asked about one by one.
	ciBatchTimeout = 2500 * time.Millisecond

	ciBatchFailedMessage = "status.projects: batched CI look-up failed; asking per repository"

	// graphQLNotFound is the type of the error GitHub reports for a
	// repository that does not exist or that the login may not see.
	graphQLNotFound = "NOT_FOUND"
	// ciSkipped is the conclusion of a check run that did not apply.
	ciSkipped = "skipped"
)

// Failures of one branch within a batch that did answer. They are cached
// like any failed look-up; the text holds nothing of the repository.
var (
	errCIRepositoryNotFound = errors.New("GitHub knows no such repository, or this login may not see it")
	errCIBranchNotFound     = errors.New("GitHub has no such branch")
)

// ciBranch is a branch of a repository on GitHub.
type ciBranch struct {
	// Repo is "owner/name".
	Repo   string
	Branch string
}

// ciBranchAnswer is what a batch learned about one branch.
type ciBranchAnswer struct {
	checks []CICheck
	err    error
}

// ciBatchQuery asks for the check runs of several branches at once. A
// branch missing from the result was not answered.
type ciBatchQuery func(ctx context.Context, branches []ciBranch) (map[ciBranch]ciBranchAnswer, error)

// ciCacheQuery is the cache entry of the CI status of branch at head.
func ciCacheQuery(branch ciBranch, head string) answerQuery {
	return answerQuery{
		Kind:    answerKindCIStatus,
		Name:    branch.Repo + "@" + branch.Branch,
		Version: head + "|" + selfFingerprint(),
		TTL:     ciStatusTTL,
	}
}

// batchOutcome is how one batch ended.
type batchOutcome struct {
	answers  map[ciBranch]ciBranchAnswer
	timedOut bool
}

// prefetch asks, in as few requests as possible, about those of repos whose
// CI status the cache cannot serve. The answers are handed out by ask, when
// status asks for them one by one.
//
// A batch that fails leaves its repositories to the one-repository look-up.
// When every batch timed out, though, the network is taken to be
// unreachable, as it is after a one-repository look-up that timed out, and
// nothing more is asked in this run.
func (l *ciLookup) prefetch(ctx context.Context, repos []inspectedRepo) {
	if l.batch == nil || !l.available() || l.unreachable.Load() {
		return
	}
	missing := l.uncached(repos)
	if len(missing) == 0 {
		return
	}

	chunks := slices.Collect(slices.Chunk(missing, ciBatchSize))
	outcomes := mapConcurrently(ctx, ciWorkers, chunks, l.askBatch)
	if !slices.ContainsFunc(outcomes, func(outcome batchOutcome) bool { return !outcome.timedOut }) {
		l.unreachable.Store(true)
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.batched == nil {
		l.batched = make(map[ciBranch]ciBranchAnswer, len(missing))
	}
	for _, outcome := range outcomes {
		maps.Copy(l.batched, outcome.answers)
	}
}

// askBatch sends one batch and logs how it went.
func (l *ciLookup) askBatch(ctx context.Context, chunk []ciBranch) batchOutcome {
	start := time.Now()
	answered, err := l.batch(ctx, chunk)
	if err != nil {
		telemetry.Logger.DebugContext(ctx, ciBatchFailedMessage,
			"repositories", len(chunk), "duration_ms", time.Since(start).Milliseconds(), "error", err.Error())
		return batchOutcome{timedOut: errors.Is(err, proc.ErrTimeout)}
	}
	telemetry.Logger.DebugContext(ctx, "status.projects: batched CI look-up",
		"repositories", len(chunk), "answered", len(answered), "duration_ms", time.Since(start).Milliseconds())
	return batchOutcome{answers: answered}
}

// uncached lists, once each and in a stable order, the branches of repos
// that have a remote and whose CI status has to be asked for.
func (l *ciLookup) uncached(repos []inspectedRepo) []ciBranch {
	files := updateAnswers.files()
	seen := make(map[ciBranch]bool, len(repos))
	var missing []ciBranch
	for _, repo := range repos {
		branch := ciBranch{Repo: repo.info.RemoteRepo, Branch: repo.state.Branch}
		if !repo.ok || branch.Repo == "" || branch.Branch == "" || seen[branch] {
			continue
		}
		seen[branch] = true
		if _, reason := readCachedAnswer[ciAnswer](updateAnswers, files, ciCacheQuery(branch, repo.state.Head)); reason != "" {
			missing = append(missing, branch)
		}
	}
	slices.SortFunc(missing, func(a, b ciBranch) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Branch, b.Branch))
	})
	return missing
}

// takeBatched returns what prefetch learned about branch, once.
func (l *ciLookup) takeBatched(branch ciBranch) (ciBranchAnswer, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	answer, ok := l.batched[branch]
	delete(l.batched, branch)
	return answer, ok
}

// ciBatchSelection is what is read of every branch: of the commit it points
// to, the name and conclusion of the latest check runs of every check suite.
// That is what the one-repository look-up lists (the REST API's
// "filter=latest"); the identifier puts them in the order it lists them in. A commit's statusCheckRollup would be one field less,
// but it leaves out runs that the REST API lists, so the two ways of asking
// would print different things.
var ciBatchSelection = fmt.Sprintf(`{ target { ... on Commit { checkSuites(first: %d) { nodes { `+
	`checkRuns(first: %d, filterBy: {checkType: LATEST}) { nodes { databaseId name conclusion } } `+
	`} } } } }`, ciBatchSuites, ciBatchRuns)

// ciBatchAlias is the name the i-th branch of a batch has in the response.
func ciBatchAlias(i int) string {
	return fmt.Sprintf("r%d", i)
}

// buildCIBatchQuery writes the GraphQL document that asks for the check
// runs of branches, the i-th under ciBatchAlias(i). ok is false for a
// repository that is not an "owner/name".
func buildCIBatchQuery(branches []ciBranch) (document string, ok bool) {
	var b strings.Builder
	b.WriteString("query {\n")
	for i, branch := range branches {
		owner, name, found := strings.Cut(branch.Repo, "/")
		if !found || owner == "" || name == "" || strings.Contains(name, "/") {
			return "", false
		}
		fmt.Fprintf(&b, "%s: repository(owner: %s, name: %s) { ref(qualifiedName: %s) %s }\n",
			ciBatchAlias(i), graphQLString(owner), graphQLString(name), graphQLString("refs/heads/"+branch.Branch), ciBatchSelection)
	}
	b.WriteString("}\n")
	return b.String(), true
}

// graphQLString quotes value as a GraphQL string literal; a JSON string is
// one.
func graphQLString(value string) string {
	quoted, err := json.Marshal(value)
	if err != nil {
		// A string always marshals.
		return `""`
	}
	return string(quoted)
}

// ciBatchResponse is the part of the GraphQL response that is read.
type ciBatchResponse struct {
	Data   map[string]*ciBatchRepository `json:"data"`
	Errors []struct {
		Type string `json:"type"`
		Path []any  `json:"path"`
	} `json:"errors"`
}

type ciBatchRepository struct {
	Ref *struct {
		Target struct {
			CheckSuites struct {
				Nodes []struct {
					CheckRuns struct {
						Nodes []ciBatchCheckRun `json:"nodes"`
					} `json:"checkRuns"`
				} `json:"nodes"`
			} `json:"checkSuites"`
		} `json:"target"`
	} `json:"ref"`
}

// ciBatchCheckRun is one check run as GraphQL reports it: the conclusion
// in upper case, and null while the run is queued or in progress.
type ciBatchCheckRun struct {
	DatabaseID int64   `json:"databaseId"`
	Name       string  `json:"name"`
	Conclusion *string `json:"conclusion"`
}

// checkRuns converts the check runs of a commit to what the one-repository
// look-up returns for it: the ciCheckRunsPerPage newest, newest first, of
// which those that were not skipped, each with the conclusion in lower case
// ("" while it runs).
func (r *ciBatchRepository) checkRuns() []CICheck {
	var runs []ciBatchCheckRun
	for _, suite := range r.Ref.Target.CheckSuites.Nodes {
		runs = append(runs, suite.CheckRuns.Nodes...)
	}
	// The REST API lists check runs by descending identifier.
	slices.SortStableFunc(runs, func(a, b ciBatchCheckRun) int { return cmp.Compare(b.DatabaseID, a.DatabaseID) })
	if len(runs) > ciCheckRunsPerPage {
		runs = runs[:ciCheckRunsPerPage]
	}

	var checks []CICheck
	for _, run := range runs {
		conclusion := ""
		if run.Conclusion != nil {
			conclusion = strings.ToLower(*run.Conclusion)
		}
		if conclusion != ciSkipped {
			checks = append(checks, CICheck{Name: run.Name, Conclusion: conclusion})
		}
	}
	return checks
}

// queryGitHubCheckRunsBatch asks the GitHub API, through one gh process and
// with the user's credentials, for the check runs of every one of branches.
func queryGitHubCheckRunsBatch(ctx context.Context, branches []ciBranch) (map[ciBranch]ciBranchAnswer, error) {
	document, ok := buildCIBatchQuery(branches)
	if !ok {
		return nil, errors.New("a remote is not an owner/name repository")
	}
	ctx, cancel := context.WithTimeout(ctx, ciBatchTimeout)
	defer cancel()

	// gh exits non-zero when any one repository could not be resolved, and
	// still prints the response with the others in it.
	out, err := proc.Output(ctx, githubCLI, "api", "graphql", "-f", "query="+document)
	if errors.Is(err, proc.ErrTimeout) {
		return nil, err
	}
	answers, parseErr := parseCIBatchResponse(out, branches)
	if parseErr != nil {
		return nil, errors.Join(parseErr, err)
	}
	return answers, nil
}

// parseCIBatchResponse reads the response to buildCIBatchQuery(branches).
// A repository GitHub does not know and a branch it does not have are
// answers (failed ones); a branch that is missing for any other reason is
// left out, and asked about on its own.
func parseCIBatchResponse(response []byte, branches []ciBranch) (map[ciBranch]ciBranchAnswer, error) {
	var parsed ciBatchResponse
	if err := json.Unmarshal(response, &parsed); err != nil {
		return nil, fmt.Errorf("reading the batched check runs: %w", err)
	}
	if parsed.Data == nil {
		return nil, errors.New("the batched CI look-up returned no data")
	}

	notFound := make(map[string]bool)
	for _, failure := range parsed.Errors {
		if alias, isAlias := firstPathElement(failure.Path); isAlias && failure.Type == graphQLNotFound {
			notFound[alias] = true
		}
	}

	answers := make(map[ciBranch]ciBranchAnswer, len(branches))
	for i, branch := range branches {
		alias := ciBatchAlias(i)
		repository, present := parsed.Data[alias]
		switch {
		case notFound[alias]:
			answers[branch] = ciBranchAnswer{err: errCIRepositoryNotFound}
		case !present || repository == nil:
			// Not answered: asked about on its own.
		case repository.Ref == nil:
			answers[branch] = ciBranchAnswer{err: errCIBranchNotFound}
		default:
			answers[branch] = ciBranchAnswer{checks: repository.checkRuns()}
		}
	}
	return answers, nil
}

// firstPathElement returns the alias a GraphQL error is about.
func firstPathElement(path []any) (string, bool) {
	if len(path) == 0 {
		return "", false
	}
	alias, ok := path[0].(string)
	return alias, ok
}
