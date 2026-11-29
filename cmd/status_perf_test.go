package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// `allbctl status` used to gather its sections one after another, so it took
// the sum of their durations. The tests below pin down the property that
// fixed it: the sections are gathered at the same time, and the command
// takes about as long as its slowest section.
//
// They assert on that structure with injected gatherers of a known duration
// rather than on the wall-clock time of the real host, which depends on what
// is installed and how busy the machine is.

const (
	// fakeSectionCount is at least the number of sections status has.
	fakeSectionCount = 16
	// fakeSectionDelay is how long each injected gatherer takes.
	fakeSectionDelay = 250 * time.Millisecond
	// concurrentBudget is the enforced budget for gathering all the fake
	// sections. Gathered concurrently they need one fakeSectionDelay
	// (250ms); one after another they need fakeSectionCount of them (4s).
	// Half of the serial time catches any return to serial gathering and
	// still leaves a slow CI runner eight times the expected duration.
	concurrentBudget = fakeSectionCount * fakeSectionDelay / 2
)

// sleepingSections returns count sections that each take delay to gather.
func sleepingSections(count int, delay time.Duration) []statusSection {
	sections := make([]statusSection, count)
	for i := range sections {
		sections[i] = statusSection{Name: fmt.Sprintf("fake-%d", i), Render: func(ctx context.Context) string {
			select {
			case <-time.After(delay):
			case <-ctx.Done():
			}
			return fmt.Sprintf("section %d\n", i)
		}}
	}
	return sections
}

// Test_StatusSections_TimeBudget enforces the time budget: gathering many
// slow sections must take about as long as one of them, not their sum.
func Test_StatusSections_TimeBudget(t *testing.T) {
	sections := sleepingSections(fakeSectionCount, fakeSectionDelay)

	start := time.Now()
	if err := streamSections(t.Context(), io.Discard, sections); err != nil {
		t.Fatalf("streamSections() error: %v", err)
	}
	elapsed := time.Since(start)

	serial := fakeSectionCount * fakeSectionDelay
	t.Logf("%d sections of %v each gathered in %v (serial: %v, budget: %v)",
		fakeSectionCount, fakeSectionDelay, elapsed.Round(time.Millisecond), serial, concurrentBudget)
	if elapsed > concurrentBudget {
		t.Errorf("gathering took %v, over the %v budget: sections are no longer gathered concurrently (serial would take %v)",
			elapsed, concurrentBudget, serial)
	}
	if elapsed < fakeSectionDelay {
		t.Errorf("gathering took %v, less than one section's %v: the sections were not waited for", elapsed, fakeSectionDelay)
	}
}

// requireAllRunningTogether wraps every section so that its gathering only
// proceeds once all sections are being gathered at the same time. Gathered
// one after another, the first section would wait forever; the returned
// function reports how many sections ran together at most.
func requireAllRunningTogether(sections []statusSection) (wrapped []statusSection, peak func() int32) {
	var running, highest atomic.Int32
	allRunning := make(chan struct{})
	var once sync.Once

	wrapped = make([]statusSection, len(sections))
	for i, section := range sections {
		wrapped[i] = statusSection{Name: section.Name, Render: func(ctx context.Context) string {
			now := running.Add(1)
			defer running.Add(-1)
			for {
				old := highest.Load()
				if now <= old || highest.CompareAndSwap(old, now) {
					break
				}
			}
			if int(now) == len(sections) {
				once.Do(func() { close(allRunning) })
			}
			select {
			case <-allRunning:
			case <-ctx.Done():
				return ""
			}
			return section.Render(ctx)
		}}
	}
	return wrapped, highest.Load
}

// Test_StatusSections_AllGatheredAtTheSameTime is the timing-free form of
// the budget test: it passes only if every section is being gathered at the
// same moment, however slow the machine is.
func Test_StatusSections_AllGatheredAtTheSameTime(t *testing.T) {
	sections, peak := requireAllRunningTogether(sleepingSections(fakeSectionCount, 0))

	ctx, cancel := context.WithTimeout(t.Context(), testDeadlock)
	defer cancel()
	if err := streamSections(ctx, io.Discard, sections); err != nil {
		t.Fatalf("only %d of %d sections were ever gathered at the same time: %v", peak(), fakeSectionCount, err)
	}
	if got := peak(); got != fakeSectionCount {
		t.Errorf("peak concurrency = %d, want all %d sections", got, fakeSectionCount)
	}
}

// Test_StatusCommandPerformance runs the real sections of `allbctl status`
// on this host and requires that they, too, are all gathered at the same
// time (which also puts the real gatherers under the race detector
// together). The durations are logged for information: they depend on the
// host, so only the structure is enforced.
func Test_StatusCommandPerformance(t *testing.T) {
	// Skip in short mode as this is a longer-running test
	if testing.Short() {
		t.Skip("Skipping performance test in short mode")
	}

	realSections := statusSections(newStatusFacts(t.Context()))
	var (
		mu    sync.Mutex
		total time.Duration
	)
	timed := make([]statusSection, len(realSections))
	for i, section := range realSections {
		timed[i] = statusSection{Name: section.Name, Render: func(ctx context.Context) string {
			start := time.Now()
			text := section.Render(ctx)
			took := time.Since(start)

			mu.Lock()
			defer mu.Unlock()
			total += took
			t.Logf("  %-17s %v", section.Name, took.Round(time.Millisecond))
			return text
		}}
	}
	sections, peak := requireAllRunningTogether(timed)

	start := time.Now()
	if err := streamSections(t.Context(), io.Discard, sections); err != nil {
		t.Fatalf("streamSections() error: %v", err)
	}
	elapsed := time.Since(start)

	if got := peak(); int(got) != len(realSections) {
		t.Errorf("only %d of the %d status sections were gathered at the same time", got, len(realSections))
	}
	mu.Lock()
	defer mu.Unlock()
	t.Logf("status gathered in %v; its sections add up to %v", elapsed.Round(time.Millisecond), total.Round(time.Millisecond))
}

// Benchmark_StreamSections measures the section runner with gatherers of a
// fixed duration: an iteration takes about one fakeSectionDelay when the
// sections are gathered concurrently and fakeSectionCount times that when
// they are not.
func Benchmark_StreamSections(b *testing.B) {
	const delay = 5 * time.Millisecond
	sections := sleepingSections(fakeSectionCount, delay)

	for b.Loop() {
		if err := streamSections(b.Context(), io.Discard, sections); err != nil {
			b.Fatalf("streamSections() error: %v", err)
		}
	}
	perOp := b.Elapsed() / time.Duration(max(b.N, 1))
	b.ReportMetric(float64(perOp)/float64(delay), "x-slowest-section")
}

// Benchmark_StatusCommand provides a benchmark for the status command on
// the real host.
func Benchmark_StatusCommand(b *testing.B) {
	// Send stdout to the null device to suppress output during the benchmark
	nullWriter, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		b.Fatalf("Failed to open %s: %v", os.DevNull, err)
	}
	oldStdout := os.Stdout
	os.Stdout = nullWriter
	defer func() {
		os.Stdout = oldStdout
		if err := nullWriter.Close(); err != nil {
			b.Errorf("Failed to close %s: %v", os.DevNull, err)
		}
	}()

	for b.Loop() {
		printSystemInfo(b.Context())
	}
}

// Test_PackageDetectionPerformance tests the async package detection specifically
func Test_PackageDetectionPerformance(t *testing.T) {
	start := time.Now()
	future := startPackageSummary(t.Context())
	if future != nil {
		captureStatusStdout(t, future.PrintResults)
	}
	duration := time.Since(start)

	t.Logf("Package detection completed in %v", duration)

	// Package detection threshold: 30 seconds is generous to account for
	// package managers that hit their 10s context timeout (pip, apt, etc).
	// On CI without those tools installed, it should be much faster.
	threshold := 30 * time.Second
	if duration > threshold {
		t.Logf("⚠️  Package detection took %v (threshold: %v)", duration, threshold)
	}
}
