package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeKubectl puts a kubectl on PATH that prints the context names in a
// file, one per line, and fails when the file is missing. HOME is the
// test's own, with a kubeconfig in it.
func fakeKubectl(t *testing.T) (logFile, contextsFile, kubeconfig string) {
	t.Helper()
	logFile = fakeScriptOnPath(t, cliKubectl, "")
	dir := filepath.Dir(logFile)
	contextsFile = filepath.Join(dir, "contexts")
	fakeExecutable(t, dir, cliKubectl, "#!/bin/sh\n"+
		"echo \"$*\" >> '"+logFile+"'\n"+
		"[ -f '"+contextsFile+"' ] || { echo 'error: invalid configuration' >&2; exit 1; }\n"+
		"cat '"+contextsFile+"'\n")

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("KUBECONFIG", "")
	kubeconfig = filepath.Join(home, ".kube", "config")
	return logFile, contextsFile, kubeconfig
}

func TestKubeContextCount_IsServedUntilTheKubeconfigChanges(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	logFile, contextsFile, kubeconfig := fakeKubectl(t)
	count := func() int {
		t.Helper()
		// A new run of allbctl each time.
		updateAnswers = answerCacheIn(dir, clock, false)
		return len(getKubeContexts(t.Context()))
	}
	expect := func(step string, wantCount, wantAsked int) {
		t.Helper()
		if got := count(); got != wantCount {
			t.Errorf("%s: %d contexts, want %d", step, got, wantCount)
		}
		if got := countLinesOf(t, logFile); got != wantAsked {
			t.Fatalf("%s: kubectl was run %d times so far, want %d", step, got, wantAsked)
		}
	}

	// A context named as EKS names them: with the account in it.
	writeTestFile(t, contextsFile, "staging\narn:aws:eks:us-east-1:222222222222:cluster/production\n")
	writeTestFile(t, kubeconfig, "current-context: staging\n")
	expect("first run", 2, 1)
	expect("second run", 2, 1)
	expect("third run", 2, 1)

	// Only the number is kept: a context's name can identify an account.
	cached := cacheFileContents(t, dir)
	if len(cached) != 1 {
		t.Fatalf("the cache holds %d entries, want 1", len(cached))
	}
	for _, leaked := range []string{"staging", "production", "222222222222", "arn:aws"} {
		if strings.Contains(cached[0], leaked) {
			t.Errorf("the cache entry holds %q:\n%s", leaked, cached[0])
		}
	}

	// A context is added: the kubeconfig grows.
	writeTestFile(t, contextsFile, "staging\nproduction\ndevelopment\n")
	writeTestFile(t, kubeconfig, "current-context: staging\n# one more context\n")
	expect("after a context was added", 3, 2)
	expect("and again", 3, 2)

	// The same size, written later (kubectl config use-context).
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(kubeconfig, later, later); err != nil {
		t.Fatal(err)
	}
	expect("after the kubeconfig was rewritten", 3, 3)

	clock.Advance(kubeContextsTTL + time.Minute)
	expect("after the count expired", 3, 4)

	updateAnswers = answerCacheIn(dir, clock, true)
	if got := len(getKubeContexts(t.Context())); got != 3 || countLinesOf(t, logFile) != 5 {
		t.Errorf("--refresh: %d contexts after %d runs of kubectl, want 3 after 5", got, countLinesOf(t, logFile))
	}
}

func TestKubeContextCount_FollowsKUBECONFIG(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	logFile, contextsFile, _ := fakeKubectl(t)
	writeTestFile(t, contextsFile, "staging\n")
	count := func() int {
		updateAnswers = answerCacheIn(dir, clock, false)
		return len(getKubeContexts(t.Context()))
	}

	count()
	other := filepath.Join(t.TempDir(), "other-kubeconfig")
	writeTestFile(t, other, "current-context: production\n")
	t.Setenv("KUBECONFIG", other)
	writeTestFile(t, contextsFile, "production\ndevelopment\n")
	if got := count(); got != 2 {
		t.Errorf("contexts with another $KUBECONFIG = %d, want 2", got)
	}
	if got := countLinesOf(t, logFile); got != 2 {
		t.Errorf("kubectl was run %d times, want 2", got)
	}
}

func TestKubeContextCount_AFailingKubectlCountsNothingAndIsRetriedSoon(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	logFile, contextsFile, _ := fakeKubectl(t) // no contexts file yet: the fake fails
	count := func() int {
		updateAnswers = answerCacheIn(dir, clock, false)
		return len(getKubeContexts(t.Context()))
	}

	if got := count(); got != 0 {
		t.Errorf("contexts of a failing kubectl = %d, want 0", got)
	}
	count()
	if got := countLinesOf(t, logFile); got != 1 {
		t.Errorf("a failing kubectl was run %d times in two runs, want once", got)
	}

	writeTestFile(t, contextsFile, "staging\n")
	clock.Advance(notConnectedTTL + time.Minute)
	if got := count(); got != 1 {
		t.Errorf("contexts once kubectl works again = %d, want 1", got)
	}
	if contexts := getKubeContexts(t.Context()); contexts == nil {
		t.Error("getKubeContexts() = nil, want a slice")
	}
}
