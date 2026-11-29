package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/aallbrig/allbctl/pkg/telemetry"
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

	// Cancel only once the first section has been written, so the stream is
	// known to be waiting on "stuck" and not still about to pick up "ready".
	out := &signalWriter{written: make(chan string, len(sections))}
	result := make(chan error, 1)
	go func() { result <- streamSections(ctx, out, sections) }()
	<-started
	<-out.written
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
	out.mu.Lock()
	got := out.buf.String()
	out.mu.Unlock()
	if got != "ready\n" {
		t.Errorf("streamSections() wrote %q, want only %q; nothing may follow the interrupted section", got, "ready\n")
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
		got := formatProjectsInline(projectsOverview{Total: 9, Repos: infos}, defaultRecentProjects)

		lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
		if len(lines) != 2+defaultRecentProjects {
			t.Fatalf("got %d lines, want a totals line, a heading and %d rows:\n%s", len(lines), defaultRecentProjects, got)
		}
		if lines[0] != "Projects: 9 total (2 dirty)" {
			t.Errorf("totals line = %q", lines[0])
		}
		if lines[1] != "  Last 5 recently touched:" {
			t.Errorf("heading = %q", lines[1])
		}
		pathWidth, remoteWidth := repoColumnWidths(infos[:defaultRecentProjects])
		for i, line := range lines[2:] {
			if want := "    " + formatRepoRow(infos[i], pathWidth, remoteWidth, true); line != want {
				t.Errorf("row %d = %q, want %q", i, line, want)
			}
		}
	})

	t.Run("fewer repositories than the limit, none dirty", func(t *testing.T) {
		got := formatProjectsInline(projectsOverview{Total: 2, Repos: []RepoInfo{repo("one", false), repo("two", false)}}, defaultRecentProjects)
		if !strings.HasPrefix(got, "Projects: 2 total\n  Last 2 recently touched:\n    ") {
			t.Errorf("formatProjectsInline() =\n%s", got)
		}
		if strings.Count(got, "\n") != 4 {
			t.Errorf("formatProjectsInline() has %d lines, want 4:\n%s", strings.Count(got, "\n"), got)
		}
	})

	t.Run("no limit lists every repository", func(t *testing.T) {
		infos := []RepoInfo{
			repo("one", false), repo("two", false), repo("three", false),
			repo("four", false), repo("five", false), repo("six", false),
		}
		got := formatProjectsInline(projectsOverview{Total: 6, Repos: infos}, 0)
		if !strings.HasPrefix(got, "Projects: 6 total\n  Recently touched (6):\n    ") {
			t.Errorf("formatProjectsInline() =\n%s", got)
		}
		if strings.Count(got, "\n") != 8 {
			t.Errorf("formatProjectsInline() has %d lines, want 8:\n%s", strings.Count(got, "\n"), got)
		}
	})

	t.Run("no repositories", func(t *testing.T) {
		if got := formatProjectsInline(projectsOverview{}, defaultRecentProjects); got != "" {
			t.Errorf("formatProjectsInline(none) = %q, want empty", got)
		}
	})
}

func Test_FormatPackageSummary(t *testing.T) {
	t.Run("rows follow the given order and skip empty managers", func(t *testing.T) {
		got := formatPackageSummary([]PackageResult{
			{Manager: "brew", Count: 42, UpdateCount: 3},
			{Manager: "pipx"},
			{Manager: "npm", Count: 7},
		}, "  ")
		want := "  brew:           42 packages (3 want updates)\n" +
			"  npm:            7 packages\n"
		if got != want {
			t.Errorf("formatPackageSummary() =\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("the subcommand's unindented form", func(t *testing.T) {
		got := formatPackageSummary([]PackageResult{{Manager: "ollama", Count: 2}}, "")
		if want := "ollama:         2 models\n"; got != want {
			t.Errorf("formatPackageSummary() = %q, want %q", got, want)
		}
	})

	t.Run("no package managers", func(t *testing.T) {
		if got, want := formatPackageSummary(nil, "  "), "  No package managers detected\n"; got != want {
			t.Errorf("formatPackageSummary(nil) = %q, want %q", got, want)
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

// captureDebugLogs points the telemetry logger at a buffer for the rest of
// the test and returns it. Records are JSON, one per line, as with --debug.
func captureDebugLogs(t *testing.T) *syncBuffer {
	t.Helper()
	previous := telemetry.Logger
	t.Cleanup(func() { telemetry.Logger = previous })

	logs := &syncBuffer{}
	telemetry.Logger = slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return logs
}

// syncBuffer is a bytes.Buffer that concurrent sections can log to.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// debugRecords decodes the records with the given message.
func debugRecords(t *testing.T, logs *syncBuffer, message string) []map[string]any {
	t.Helper()
	var records []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(logs.String()), "\n") {
		if line == "" {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line %q is not JSON: %v", line, err)
		}
		if record[slog.MessageKey] == message {
			records = append(records, record)
		}
	}
	return records
}

func Test_StreamSections_LogsHowLongEverySectionTook(t *testing.T) {
	logs := captureDebugLogs(t)
	const slowFor = 30 * time.Millisecond
	sections := []statusSection{
		fixedSection("quick", "quick\n"),
		{Name: "slow", Render: func(context.Context) string {
			time.Sleep(slowFor)
			return "slow\n"
		}},
		fixedSection("empty", ""),
	}

	var out bytes.Buffer
	if err := streamSections(t.Context(), &out, sections); err != nil {
		t.Fatalf("streamSections() error: %v", err)
	}

	durations := map[string]float64{}
	for _, record := range debugRecords(t, logs, sectionTimingMessage) {
		name, ok := record["section"].(string)
		if !ok {
			t.Fatalf("record %v has no section name", record)
		}
		duration, ok := record["duration_ms"].(float64)
		if !ok {
			t.Fatalf("record %v has no numeric duration_ms", record)
		}
		if _, repeated := durations[name]; repeated {
			t.Errorf("section %q was timed more than once", name)
		}
		durations[name] = duration
	}

	for _, section := range sections {
		if _, timed := durations[section.Name]; !timed {
			t.Errorf("no %s record for section %q; got %v", sectionTimingMessage, section.Name, durations)
		}
	}
	if got := durations["slow"]; got < float64(slowFor.Milliseconds()) {
		t.Errorf("the slow section was timed at %vms, want at least %dms", got, slowFor.Milliseconds())
	}
}

func Test_StreamSections_StartsOneSpanPerSection(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	sections := []statusSection{fixedSection("first", "1\n"), fixedSection("second", "2\n")}
	var out bytes.Buffer
	if err := streamSections(t.Context(), &out, sections); err != nil {
		t.Fatalf("streamSections() error: %v", err)
	}

	ended := spans.Ended()
	names := make([]string, 0, len(ended))
	for _, span := range ended {
		names = append(names, span.Name())
	}
	slices.Sort(names)
	if want := []string{"status.section.first", "status.section.second"}; !slices.Equal(names, want) {
		t.Errorf("ended spans = %v, want %v", names, want)
	}
}
