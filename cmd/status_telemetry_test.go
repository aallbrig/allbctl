package cmd

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// sampleStatusDetected is what the fake reporters of these tests found.
func sampleStatusDetected() statusDetected {
	return statusDetected{
		Summary: systemSummary{
			OS:       "ubuntu 24.04",
			Hostname: "dev-laptop",
			Shell:    "/bin/bash",
			Terminal: "tmux",
			Memory:   "31.2 GiB",
		},
		DiskCount: 2,
		Runtimes:  "Go (1.24.0 → 1.25.0), Python (3.12.1)",
		Browsers:  []BrowserInfo{{Name: "Firefox", Version: "130.0"}, {Name: "Chromium", Version: "128.0"}},
	}
}

// fixedStatusReporters report sampleStatusDetected in either format, and
// fail the text report with textErr when it is set.
func fixedStatusReporters(textErr error) statusReporters {
	return statusReporters{
		text: func(context.Context) (statusDetected, error) {
			if textErr != nil {
				return statusDetected{}, textErr
			}
			return sampleStatusDetected(), nil
		},
		json: func(context.Context) (output.StatusData, statusDetected) {
			return output.StatusData{}, sampleStatusDetected()
		},
	}
}

// statusTelemetryRecord is the telemetry of one status run: its log
// records, without their timestamps, and the attributes set on its span.
type statusTelemetryRecord struct {
	Logs       string
	Attributes []string
}

// recordStatusRun runs status in the given output format with the given
// reporters and returns what it recorded in telemetry.
func recordStatusRun(ctx context.Context, t *testing.T, format string, reporters statusReporters) (statusTelemetryRecord, error) {
	t.Helper()

	previousFormat, previousLogger := outputFlag, telemetry.Logger
	t.Cleanup(func() { outputFlag, telemetry.Logger = previousFormat, previousLogger })
	outputFlag = outputFormat(format)

	var logs bytes.Buffer
	telemetry.Logger = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
			if attr.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return attr
		},
	}))

	spans := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	ctx, span := provider.Tracer(tracerName).Start(ctx, "status.printSystemInfo")

	cmd := &cobra.Command{Use: "status"}
	cmd.SetOut(&bytes.Buffer{})
	err := runStatus(ctx, cmd, reporters)
	span.End()

	record := statusTelemetryRecord{Logs: logs.String()}
	for _, ended := range spans.Ended() {
		for _, attr := range ended.Attributes() {
			record.Attributes = append(record.Attributes, string(attr.Key)+"="+attr.Value.String())
		}
	}
	slices.Sort(record.Attributes)
	return record, err
}

func TestRunStatus_RecordsTheSameTelemetryInBothFormats(t *testing.T) {
	text, err := recordStatusRun(t.Context(), t, outputText, fixedStatusReporters(nil))
	if err != nil {
		t.Fatalf("text status failed: %v", err)
	}
	json, err := recordStatusRun(t.Context(), t, outputJSON, fixedStatusReporters(nil))
	if err != nil {
		t.Fatalf("json status failed: %v", err)
	}

	wantLog := `level=INFO msg=status.system_info os="ubuntu 24.04" hostname=dev-laptop shell=/bin/bash ` +
		`terminal=tmux memory="31.2 GiB" disk_count=2 runtimes_count=2 ` +
		`runtimes="Go (1.24.0 → 1.25.0), Python (3.12.1)" browsers="[Firefox Chromium]"` + "\n"
	wantAttributes := []string{
		"browser_count=2", "disk_count=2", "hostname=dev-laptop", "os=ubuntu 24.04", "runtime_count=2",
	}

	for format, got := range map[string]statusTelemetryRecord{outputText: text, outputJSON: json} {
		if got.Logs != wantLog {
			t.Errorf("--output %s logged\n  %q\nwant\n  %q", format, got.Logs, wantLog)
		}
		if !slices.Equal(got.Attributes, wantAttributes) {
			t.Errorf("--output %s set span attributes %v, want %v", format, got.Attributes, wantAttributes)
		}
	}
}

func TestRunStatus_AnIncompleteReportIsNotRecorded(t *testing.T) {
	t.Run("text output that could not be written", func(t *testing.T) {
		got, err := recordStatusRun(t.Context(), t, outputText, fixedStatusReporters(errors.New("stdout closed")))
		if err != nil {
			t.Errorf("runStatus() = %v, want nil: there is nobody to report to", err)
		}
		if strings.Contains(got.Logs, "status.system_info") || len(got.Attributes) > 0 {
			t.Errorf("recorded %+v, want nothing", got)
		}
	})

	t.Run("interrupted json output", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		got, err := recordStatusRun(ctx, t, outputJSON, fixedStatusReporters(nil))
		if !errors.Is(err, errInterrupted) {
			t.Errorf("runStatus() = %v, want errInterrupted", err)
		}
		if got.Logs != "" || len(got.Attributes) > 0 {
			t.Errorf("recorded %+v, want nothing", got)
		}
	})
}

// The JSON output renders the recorded "runtimes" value from what it has
// already probed; it must read like the text output's "Runtimes:" line.
func Test_RuntimesInlineWithUpdates(t *testing.T) {
	probed := []RuntimeInfo{
		{Name: "Go", Version: "go version go1.24.0 linux/amd64", Category: categoryLanguage},
		{Name: "Node.js", Version: "v22.1.0", Category: categoryLanguage},
		{Name: "Python", Version: "Python 3.12.1", Category: categoryLanguage},
		{Name: "Ruby", Version: "", Category: categoryLanguage},
		{Name: "nvm", Version: "0.40.1", Category: categoryVersionManager},
	}
	updates := toolUpdates{
		{Name: "Go", Version: "1.24.0"}:      {Current: "1.24.0", Available: "1.25.0"},
		{Name: "Node.js", Version: "22.1.0"}: {Current: "22.1.0", Available: "24.0.0", IsLTS: true},
		{Name: "Python", Version: "3.12.1"}:  nil,
	}

	got := runtimesInlineWithUpdates(probed, updates)
	want := "Go (1.24.0 → 1.25.0), Node.js (22.1.0 → 24.0.0 (LTS)), Python (3.12.1)"
	if got != want {
		t.Errorf("runtimesInlineWithUpdates() = %q, want %q", got, want)
	}

	// The same runtimes and hints through the text output's formatter.
	text := formatRuntimesInline(probed[:3], func(name, version string) string {
		return formatUpdateArrow(version, updates[versionQuery{Name: name, Version: version}])
	})
	if got != text {
		t.Errorf("JSON path recorded %q, text path %q", got, text)
	}
	if count := countRuntimes(got); count != 3 {
		t.Errorf("countRuntimes() = %d, want 3", count)
	}
}
