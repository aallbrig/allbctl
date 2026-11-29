package cmd

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

// rendezvousTimeout is how long a test waits for work that should be
// running concurrently before concluding that it is not.
const rendezvousTimeout = 5 * time.Second

// barrier is passed by every one of size callers only once all of them have
// arrived: work that runs one item at a time never gets through it.
type barrier struct {
	arrived sync.WaitGroup
	open    chan struct{}
}

func newBarrier(size int) *barrier {
	b := &barrier{open: make(chan struct{})}
	b.arrived.Add(size)
	go func() {
		b.arrived.Wait()
		close(b.open)
	}()
	return b
}

// pass reports whether every caller arrived before ctx ended.
func (b *barrier) pass(ctx context.Context) bool {
	b.arrived.Done()
	select {
	case <-b.open:
		return true
	case <-ctx.Done():
		return false
	}
}

func Test_SummarizePackageManager_ListsAndChecksUpdatesTogether(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), rendezvousTimeout)
	defer cancel()

	// Each probe finishes only once the other one has started.
	both := newBarrier(2)
	probes := packageProbes{
		list: func(ctx context.Context, _ string) string {
			if !both.pass(ctx) {
				return ""
			}
			return "alpha 1.0\nbeta 2.0\ngamma 3.0\n"
		},
		updates: func(ctx context.Context, _ string) int {
			if !both.pass(ctx) {
				return 0
			}
			return 2
		},
	}

	got := summarizePackageManager(ctx, "sample-manager", probes)
	want := PackageResult{Manager: "sample-manager", Count: 3, UpdateCount: 2}
	if got != want {
		t.Errorf("summarizePackageManager() = %+v, want %+v (the listing and the update check must run concurrently)", got, want)
	}
}

func Test_SummarizePackageManager_NoPackagesMeansNoUpdates(t *testing.T) {
	probes := packageProbes{
		list:    func(context.Context, string) string { return "" },
		updates: func(context.Context, string) int { return 4 },
	}
	got := summarizePackageManager(t.Context(), "sample-manager", probes)
	if want := (PackageResult{Manager: "sample-manager"}); got != want {
		t.Errorf("summarizePackageManager() = %+v, want %+v", got, want)
	}
}

func Test_SummarizePackageManagers(t *testing.T) {
	managers := []string{"sample-a", "sample-b", "sample-c", "sample-d"}
	listings := map[string]string{
		"sample-a": "one\n",
		"sample-b": "",
		"sample-c": "one\ntwo\nthree\n",
		"sample-d": "one\ntwo\n",
	}
	updates := map[string]int{"sample-a": 1, "sample-b": 9, "sample-c": 0, "sample-d": 2}

	t.Run("managers run concurrently and keep their order", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), rendezvousTimeout)
		defer cancel()

		// No listing finishes until every manager's listing has started.
		all := newBarrier(len(managers))
		probes := packageProbes{
			list: func(ctx context.Context, manager string) string {
				if !all.pass(ctx) {
					return ""
				}
				return listings[manager]
			},
			updates: func(_ context.Context, manager string) int { return updates[manager] },
		}

		got := summarizePackageManagers(ctx, managers, probes)
		want := []PackageResult{
			{Manager: "sample-a", Count: 1, UpdateCount: 1},
			{Manager: "sample-b"},
			{Manager: "sample-c", Count: 3},
			{Manager: "sample-d", Count: 2, UpdateCount: 2},
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("summarizePackageManagers() =\n%+v\nwant\n%+v", got, want)
		}
	})

	t.Run("no more than the worker limit at once", func(t *testing.T) {
		var mu sync.Mutex
		running, peak := 0, 0
		probes := packageProbes{
			list: func(context.Context, string) string {
				mu.Lock()
				running++
				peak = max(peak, running)
				mu.Unlock()
				time.Sleep(time.Millisecond)
				mu.Lock()
				running--
				mu.Unlock()
				return "one\n"
			},
			updates: func(context.Context, string) int { return 0 },
		}

		many := make([]string, 4*statusProbeWorkers)
		for i := range many {
			many[i] = fmt.Sprintf("sample-%d", i)
		}
		got := summarizePackageManagers(t.Context(), many, probes)
		if len(got) != len(many) {
			t.Fatalf("got %d results, want %d", len(got), len(many))
		}
		if peak > statusProbeWorkers {
			t.Errorf("%d listings ran at once, want at most %d", peak, statusProbeWorkers)
		}
	})

	t.Run("a cancelled context still names every manager", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		probes := packageProbes{
			list:    func(context.Context, string) string { return "one\n" },
			updates: func(context.Context, string) int { return 1 },
		}

		got := summarizePackageManagers(ctx, managers, probes)
		for i, result := range got {
			if want := (PackageResult{Manager: managers[i]}); result != want {
				t.Errorf("result %d = %+v, want %+v", i, result, want)
			}
		}
	})
}

func Test_DetectDatabases(t *testing.T) {
	names := []string{"sample-a", "sample-b", "sample-c", "sample-d"}

	ctx, cancel := context.WithTimeout(t.Context(), rendezvousTimeout)
	defer cancel()

	// No probe finishes until every database's probe has started.
	all := newBarrier(len(names))
	detect := func(ctx context.Context, name string) *DatabaseInfo {
		if !all.pass(ctx) || name == "sample-b" {
			// sample-b stands for a database that is not installed.
			return nil
		}
		return &DatabaseInfo{Name: name}
	}

	got := databaseNames(detectDatabases(ctx, names, detect))
	if want := []string{"sample-a", "sample-c", "sample-d"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("detectDatabases() found %v, want %v (probed concurrently, in the order of names)", got, want)
	}
}
