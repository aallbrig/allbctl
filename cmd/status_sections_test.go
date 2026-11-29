package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// testDeadlock is how long a test waits for something that happens at once
// when the code is correct. It is only ever reached by a failing test, so it
// is generous enough for the slowest CI runner.
const testDeadlock = 30 * time.Second

// fixedSection returns a section that renders text without gathering anything.
func fixedSection(name, text string) statusSection {
	return statusSection{Name: name, Render: func(context.Context) string { return text }}
}

// signalWriter collects what is written to it and announces every write.
type signalWriter struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	written chan string
}

func (w *signalWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	n, err := w.buf.Write(p)
	w.mu.Unlock()
	w.written <- string(p)
	return n, err
}

func Test_StreamSections_WritesInListOrderWhateverFinishesFirst(t *testing.T) {
	// Every section waits for the one after it, so they finish in exactly
	// the reverse of the order they must be written in.
	const count = 8
	done := make([]chan struct{}, count+1)
	for i := range done {
		done[i] = make(chan struct{})
	}
	close(done[count])

	sections := make([]statusSection, count)
	var want strings.Builder
	for i := range sections {
		text := fmt.Sprintf("section %d\n", i)
		want.WriteString(text)
		sections[i] = statusSection{Name: strconv.Itoa(i), Render: func(context.Context) string {
			<-done[i+1]
			close(done[i])
			return text
		}}
	}

	var out bytes.Buffer
	if err := streamSections(t.Context(), &out, sections); err != nil {
		t.Fatalf("streamSections() error: %v", err)
	}
	if out.String() != want.String() {
		t.Errorf("streamSections() wrote\n%s\nwant\n%s", out.String(), want.String())
	}
}

func Test_StreamSections_WritesEarlySectionsBeforeLaterOnesFinish(t *testing.T) {
	// The last section only finishes after the first one has been written:
	// were output held back until everything is gathered, this would hang.
	out := &signalWriter{written: make(chan string, 3)}
	firstWritten := make(chan struct{})
	sections := []statusSection{
		fixedSection("first", "first\n"),
		{Name: "slow", Render: func(ctx context.Context) string {
			select {
			case <-firstWritten:
				return "slow\n"
			case <-ctx.Done():
				return "cancelled\n"
			}
		}},
		fixedSection("last", "last\n"),
	}

	ctx, cancel := context.WithTimeout(t.Context(), testDeadlock)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- streamSections(ctx, out, sections) }()

	select {
	case got := <-out.written:
		if got != "first\n" {
			t.Fatalf("first write = %q, want the first section", got)
		}
	case err := <-result:
		t.Fatalf("streamSections() returned (%v) without writing the first section while a later one was pending", err)
	}
	close(firstWritten)

	if err := <-result; err != nil {
		t.Fatalf("streamSections() error: %v (the first section was not written while a later one was pending)", err)
	}
	if got, want := out.buf.String(), "first\nslow\nlast\n"; got != want {
		t.Errorf("streamSections() wrote %q, want %q", got, want)
	}
}

func Test_StreamSections_StopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan struct{})
	sections := []statusSection{
		fixedSection("ready", "ready\n"),
		{Name: "stuck", Render: func(ctx context.Context) string {
			close(started)
			<-ctx.Done()
			return "too late\n"
		}},
		fixedSection("after", "after\n"),
	}

	var out bytes.Buffer
	result := make(chan error, 1)
	go func() { result <- streamSections(ctx, &out, sections) }()
	<-started
	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("streamSections() error = %v, want context.Canceled", err)
		}
		if err != nil && !strings.Contains(err.Error(), "stuck") {
			t.Errorf("error %q does not name the section that was pending", err)
		}
	case <-time.After(testDeadlock):
		t.Fatal("streamSections() kept waiting after its context was cancelled")
	}
	if strings.Contains(out.String(), "after") {
		t.Errorf("streamSections() wrote %q; nothing may follow the interrupted section", out.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("pipe closed") }

func Test_StreamSections_ReportsWriteErrors(t *testing.T) {
	err := streamSections(t.Context(), failingWriter{}, []statusSection{fixedSection("only", "text")})
	if err == nil || !strings.Contains(err.Error(), "only") || !strings.Contains(err.Error(), "pipe closed") {
		t.Errorf("streamSections() error = %v, want the section name and the write error", err)
	}
}

func Test_MapConcurrently(t *testing.T) {
	t.Run("results keep the order of the items", func(t *testing.T) {
		items := []int{5, 4, 3, 2, 1, 0}
		// Item i waits for item i+1, so calls finish in reverse order.
		done := make([]chan struct{}, len(items)+1)
		for i := range done {
			done[i] = make(chan struct{})
		}
		close(done[len(items)])

		got := mapConcurrently(t.Context(), len(items), []int{0, 1, 2, 3, 4, 5}, func(_ context.Context, i int) int {
			<-done[i+1]
			close(done[i])
			return items[i]
		})
		if fmt.Sprint(got) != fmt.Sprint(items) {
			t.Errorf("mapConcurrently() = %v, want %v", got, items)
		}
	})

	t.Run("never more than limit calls at once, and limit is reached", func(t *testing.T) {
		const limit, count = 3, 12
		var running, peak atomic.Int32
		// The first calls wait until limit of them are running: that can
		// only happen if limit calls really run at the same time.
		limitReached := make(chan struct{})
		var reachOnce sync.Once

		ctx, cancel := context.WithTimeout(t.Context(), testDeadlock)
		defer cancel()
		mapConcurrently(ctx, limit, make([]struct{}, count), func(ctx context.Context, _ struct{}) struct{} {
			now := running.Add(1)
			defer running.Add(-1)
			for {
				old := peak.Load()
				if now <= old || peak.CompareAndSwap(old, now) {
					break
				}
			}
			if now >= limit {
				reachOnce.Do(func() { close(limitReached) })
			}
			select {
			case <-limitReached:
			case <-ctx.Done():
			}
			return struct{}{}
		})

		if ctx.Err() != nil {
			t.Fatalf("only %d of %d workers ever ran at the same time", peak.Load(), limit)
		}
		if got := peak.Load(); got != limit {
			t.Errorf("peak concurrency = %d, want exactly the limit %d", got, limit)
		}
	})

	t.Run("a cancelled context starts nothing further", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var calls atomic.Int32
		got := mapConcurrently(ctx, 1, []int{1, 2, 3, 4}, func(_ context.Context, i int) int {
			calls.Add(1)
			cancel()
			return i
		})
		// The second call may already have been admitted when the first one
		// cancels; the rest must be skipped.
		if n := calls.Load(); n < 1 || n > 2 {
			t.Errorf("fn ran %d times after cancellation, want 1 or 2", n)
		}
		if got[0] != 1 || got[2] != 0 || got[3] != 0 {
			t.Errorf("mapConcurrently() = %v, want the first result and zero values for skipped items", got)
		}
	})

	t.Run("no items", func(t *testing.T) {
		got := mapConcurrently(t.Context(), 0, nil, func(_ context.Context, i int) int { return i })
		if len(got) != 0 {
			t.Errorf("mapConcurrently(nil) = %v, want empty", got)
		}
	})
}

func Test_FormatProjectsInline(t *testing.T) {
	modified := time.Date(2026, 1, 2, 15, 4, 0, 0, time.UTC)
	repo := func(path string, dirty bool) RepoInfo {
		return RepoInfo{Path: path, RemoteRepo: "example/" + path, ModTime: modified, Dirty: dirty}
	}

	t.Run("lists at most the limit and counts every repository", func(t *testing.T) {
		infos := []RepoInfo{
			repo("one", true), repo("two", false), repo("three", false),
			repo("four", false), repo("five", false), repo("six", true), repo("seven", false),
		}
		got := formatProjectsInline(9, infos)

		lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
		if len(lines) != 2+statusProjectsLimit {
			t.Fatalf("got %d lines, want a totals line, a heading and %d rows:\n%s", len(lines), statusProjectsLimit, got)
		}
		if lines[0] != "Projects: 9 total (2 dirty)" {
			t.Errorf("totals line = %q", lines[0])
		}
		if lines[1] != "  Last 5 recently touched:" {
			t.Errorf("heading = %q", lines[1])
		}
		pathWidth, remoteWidth := repoColumnWidths(infos[:statusProjectsLimit])
		for i, line := range lines[2:] {
			if want := "    " + formatRepoRow(infos[i], pathWidth, remoteWidth, true); line != want {
				t.Errorf("row %d = %q, want %q", i, line, want)
			}
		}
	})

	t.Run("fewer repositories than the limit, none dirty", func(t *testing.T) {
		got := formatProjectsInline(2, []RepoInfo{repo("one", false), repo("two", false)})
		if !strings.HasPrefix(got, "Projects: 2 total\n  Last 2 recently touched:\n    ") {
			t.Errorf("formatProjectsInline() =\n%s", got)
		}
		if strings.Count(got, "\n") != 4 {
			t.Errorf("formatProjectsInline() has %d lines, want 4:\n%s", strings.Count(got, "\n"), got)
		}
	})
}

func Test_FormatPackageSummary(t *testing.T) {
	future := func(results ...PackageResult) *PackageSummaryFuture {
		f := &PackageSummaryFuture{resultChan: make(chan PackageResult, len(results))}
		for _, result := range results {
			f.managers = append(f.managers, result.Manager)
		}
		// Results arrive in the reverse of detection order.
		for _, result := range slices.Backward(results) {
			f.resultChan <- result
		}
		return f
	}

	t.Run("rows follow detection order and skip empty managers", func(t *testing.T) {
		got := formatPackageSummary(t.Context(), future(
			PackageResult{Manager: "brew", Count: 42, UpdateCount: 3},
			PackageResult{Manager: "pipx"},
			PackageResult{Manager: "npm", Count: 7},
		))
		want := "  " + formatPackageCount("brew", 42, 3) + "\n" +
			"  " + formatPackageCount("npm", 7, 0) + "\n"
		if got != want {
			t.Errorf("formatPackageSummary() =\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("matches what PrintResults prints", func(t *testing.T) {
		results := []PackageResult{{Manager: "brew", Count: 42, UpdateCount: 3}, {Manager: "npm", Count: 7}}
		printed := captureStatusStdout(t, future(results...).PrintResults)
		if got := formatPackageSummary(t.Context(), future(results...)); got != printed {
			t.Errorf("formatPackageSummary() = %q, PrintResults printed %q", got, printed)
		}
		printedNone := captureStatusStdout(t, (*PackageSummaryFuture)(nil).PrintResults)
		if got := formatPackageSummary(t.Context(), nil); got != printedNone {
			t.Errorf("formatPackageSummary(nil) = %q, PrintResults printed %q", got, printedNone)
		}
	})

	t.Run("stops waiting when cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		pending := &PackageSummaryFuture{resultChan: make(chan PackageResult), managers: []string{"brew"}}
		if got := formatPackageSummary(ctx, pending); got != "" {
			t.Errorf("formatPackageSummary(cancelled) = %q, want empty", got)
		}
	})
}

func Test_WithConcurrentUpdateHints(t *testing.T) {
	// Tools the update checker knows nothing about, so no network is used:
	// each version comes back unchanged.
	format := func(describe func(name, version string) string) string {
		return fmt.Sprintf("a=%s b=%s c=%s",
			describe("status-test-tool-a", "1.0"), describe("status-test-tool-b", ""), describe("status-test-tool-c", "3.0"))
	}
	if got, want := withConcurrentUpdateHints(t.Context(), format), "a=1.0 b= c=3.0"; got != want {
		t.Errorf("withConcurrentUpdateHints() = %q, want %q", got, want)
	}

	// Cancelled look-ups fall back to the plain version.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, want := withConcurrentUpdateHints(ctx, format), "a=1.0 b= c=3.0"; got != want {
		t.Errorf("withConcurrentUpdateHints(cancelled) = %q, want %q", got, want)
	}
}

// printCloudNativeForStatus is the print-as-you-go form of the cloud-native
// block; the status section must render the same text. The connectivity
// mark depends on the network at the moment of each call, so it is not
// compared.
func Test_CloudNativeSection_MatchesPrintedForm(t *testing.T) {
	if testing.Short() {
		t.Skip("queries the cloud CLIs installed on this host")
	}
	withoutMarks := strings.NewReplacer("✓", "?", "✗", "?")

	printed := captureStatusStdout(t, func() { printCloudNativeForStatus(t.Context()) })
	rendered := renderCloudNativeSummary(t.Context()) + "\n"
	if withoutMarks.Replace(rendered) != withoutMarks.Replace(printed) {
		t.Errorf("status renders the cloud-native block as\n%s\nbut printCloudNativeForStatus prints\n%s", rendered, printed)
	}
}

func Test_StatusSections_NamesAreUniqueAndOrdered(t *testing.T) {
	sections := statusSections(newStatusFacts(t.Context()))
	want := []string{
		"summary", "cpu", "gpu", "memory", "disks", "hardware", "runtimes", "databases",
		"network", "ports", "browsers", "ai-agents", "package-managers", "packages", "cloud-native", "projects",
	}
	got := make([]string, 0, len(sections))
	for _, section := range sections {
		if section.Render == nil {
			t.Errorf("section %q has no Render", section.Name)
		}
		got = append(got, section.Name)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("status sections are %v, want %v", got, want)
	}
}
