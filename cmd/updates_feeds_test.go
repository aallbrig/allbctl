package cmd

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Sample responses of the release feeds, trimmed to a few entries.
const (
	sampleNodeIndex = `[
		{"version": "v25.2.1", "lts": false},
		{"version": "v24.11.1", "lts": "Krypton"},
		{"version": "v22.21.1", "lts": "Jod"}
	]`
	samplePythonCycles = `[
		{"cycle": "3.14", "latest": "3.14.0", "lts": false},
		{"cycle": "3.13", "latest": "3.13.9", "lts": false}
	]`
	sampleRubyCycles = `[
		{"cycle": "3.4", "latest": "3.4.7", "lts": false},
		{"cycle": "3.3", "latest": "3.3.10", "lts": false}
	]`
	sampleGoReleases = `[
		{"version": "go1.26rc1", "stable": false},
		{"version": "go1.25.4", "stable": true}
	]`
	samplePyPIPip = `{
		"info": {"name": "pip", "version": "25.3", "yanked": false, "yanked_reason": null},
		"releases": {"25.2": [], "25.3": [], "26.0b1": []}
	}`
	sampleNpmRelease    = `{"tag_name": "v11.6.2", "prerelease": false}`
	sampleOllamaRelease = `{"tag_name": "v0.12.11", "prerelease": false}`
)

// feedServer is a local stand-in for every release feed.
type feedServer struct {
	*httptest.Server

	mu sync.Mutex
	// requests counts the requests per path.
	requests map[string]int
	// gone lists the paths answered with 404, as a feed that moved away is.
	gone map[string]bool
}

func (s *feedServer) requestsFor(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[path]
}

func (s *feedServer) remove(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gone[path] = true
}

// newFeedServer serves the sample feeds and points releaseFeeds at itself
// for the rest of the test. The update cache is the test's own, too.
func newFeedServer(t *testing.T) *feedServer {
	t.Helper()
	bodies := map[string]string{
		"/node/index.json":                     sampleNodeIndex,
		"/eol/python.json":                     samplePythonCycles,
		"/eol/ruby.json":                       sampleRubyCycles,
		"/go/dl":                               sampleGoReleases,
		"/pypi/pip/json":                       samplePyPIPip,
		"/repos/npm/cli/releases/latest":       sampleNpmRelease,
		"/repos/ollama/ollama/releases/latest": sampleOllamaRelease,
	}

	server := &feedServer{requests: map[string]int{}, gone: map[string]bool{}}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		server.mu.Lock()
		server.requests[r.URL.Path]++
		gone := server.gone[r.URL.Path]
		server.mu.Unlock()

		body, known := bodies[r.URL.Path]
		if !known || gone {
			http.NotFound(w, r)
			return
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Errorf("writing the response for %s: %v", r.URL.Path, err)
		}
	}))
	t.Cleanup(server.Close)

	previous := releaseFeeds
	t.Cleanup(func() { releaseFeeds = previous })
	releaseFeeds = releaseFeedURLs{
		Node:            server.URL + "/node/index.json",
		Python:          server.URL + "/eol/python.json",
		Ruby:            server.URL + "/eol/ruby.json",
		Go:              server.URL + "/go/dl?mode=json",
		Pip:             server.URL + "/pypi/pip/json",
		GitHubLatestFmt: server.URL + "/repos/%s/releases/latest",
	}
	return server
}

func TestEveryReleaseFeedYieldsItsNewestVersion(t *testing.T) {
	newFeedServer(t)
	useUpdateAnswers(t, newTestClock())

	want := map[string]struct {
		latest string
		isLTS  bool
	}{
		"node.js": {"24.11.1", true},
		"node":    {"24.11.1", true},
		"python":  {"3.14.0", false},
		"go":      {"1.25.4", false},
		"ruby":    {"3.4.7", false},
		mgrNpm:    {"11.6.2", false},
		mgrPip:    {"25.3", false},
		mgrOllama: {"0.12.11", false},
	}

	// A source added to the table without a sample here is not tested.
	sources := slices.Sorted(maps.Keys(latestVersionSources))
	if covered := slices.Sorted(maps.Keys(want)); !slices.Equal(sources, covered) {
		t.Fatalf("release sources are %v, but this test covers %v", sources, covered)
	}

	for _, tool := range sources {
		t.Run(tool, func(t *testing.T) {
			update, err := lookupVersionUpdate(t.Context(), tool, "0.0.1")
			if err != nil {
				t.Fatalf("lookupVersionUpdate(%s) error: %v", tool, err)
			}
			expected := want[tool]
			if update == nil || update.Available != expected.latest || update.IsLTS != expected.isLTS {
				t.Errorf("lookupVersionUpdate(%s) = %+v, want an update to %s (LTS: %v)", tool, update, expected.latest, expected.isLTS)
			}
		})
	}
}

func TestPipIsLookedUpOnPyPI(t *testing.T) {
	// pypa/pip publishes tags but no GitHub releases, so GitHub's
	// releases/latest answers 404 for it on every request.
	if got, want := publicReleaseFeeds().Pip, "https://pypi.org/pypi/pip/json"; got != want {
		t.Errorf("pip's release feed is %q, want %q", got, want)
	}

	server := newFeedServer(t)
	useUpdateAnswers(t, newTestClock())

	update, err := lookupVersionUpdate(t.Context(), mgrPip, "24.0")
	if err != nil || update == nil || update.Available != "25.3" {
		t.Fatalf("lookupVersionUpdate(pip, 24.0) = %+v, %v; want an update to 25.3", update, err)
	}
	if got := server.requestsFor("/pypi/pip/json"); got != 1 {
		t.Errorf("PyPI was asked %d times, want once", got)
	}
	if got := server.requestsFor("/repos/pypa/pip/releases/latest"); got != 0 {
		t.Errorf("GitHub was asked %d times for pip's releases; it has none", got)
	}
}

func TestPickPyPIVersion(t *testing.T) {
	var current, yanked pypiProject
	current.Info.Version = "25.3"
	yanked.Info.Version, yanked.Info.Yanked = "25.4", true

	if got := pickPyPIVersion(current); got != "25.3" {
		t.Errorf("pickPyPIVersion() = %q, want 25.3", got)
	}
	if got := pickPyPIVersion(yanked); got != "" {
		t.Errorf("pickPyPIVersion() of a yanked release = %q, want empty", got)
	}
	if got := pickPyPIVersion(pypiProject{}); got != "" {
		t.Errorf("pickPyPIVersion() of an empty document = %q, want empty", got)
	}
}

func TestADeadReleaseFeedIsNotAskedAgainByEveryRun(t *testing.T) {
	logs := captureDebugLogs(t)
	server := newFeedServer(t)
	server.remove("/pypi/pip/json")
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)

	for run := range 3 {
		// Every run of allbctl starts with nothing remembered in memory.
		updateAnswers = answerCacheIn(dir, clock, false)
		update := checkVersionUpdate(t.Context(), mgrPip, "24.0")
		if update != nil {
			t.Errorf("run %d: checkVersionUpdate(pip) = %+v, want no update hint from a dead feed", run, update)
		}
	}
	if got := server.requestsFor("/pypi/pip/json"); got != 1 {
		t.Errorf("the dead feed was requested %d times in three runs, want once", got)
	}

	failures := debugRecords(t, logs, "version-check.failed")
	if len(failures) != 3 {
		t.Fatalf("got %d version-check.failed records, want one per run", len(failures))
	}
	if first, ok := failures[0]["error"].(string); !ok || !strings.Contains(first, "404") {
		t.Errorf("the first failure is %q, want the 404", failures[0]["error"])
	}
	if later, ok := failures[2]["error"].(string); !ok || !strings.Contains(later, "not asked again yet") {
		t.Errorf("a later failure is %q, want it marked as remembered", failures[2]["error"])
	}

	// Once the failure has aged out, the feed (now back) is asked again.
	clock.Advance(failedAnswerTTL)
	server.mu.Lock()
	server.gone = map[string]bool{}
	server.mu.Unlock()
	updateAnswers = answerCacheIn(dir, clock, false)
	if update := checkVersionUpdate(t.Context(), mgrPip, "24.0"); update == nil || update.Available != "25.3" {
		t.Errorf("after %s: checkVersionUpdate(pip) = %+v, want an update to 25.3", failedAnswerTTL, update)
	}
}
