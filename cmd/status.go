package cmd

import (
	"context"
	"fmt"
	"os"
	"os/user"
	"strings"
	"sync"

	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/outputschema"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// statusUnknown is shown wherever a value could not be determined.
const statusUnknown = "Unknown"

// StatusCmd represents status command
var StatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Display system information (like neofetch)",
	// `allbctl status <typo>` must fail rather than run the full status.
	Args: noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := commandContext(cmd)
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.printSystemInfo",
			trace.WithAttributes(attribute.String("command", "status")),
		)
		defer span.End()
		return runStatus(ctx, cmd, hostStatusReporters)
	},
}

// statusDetected is what one run of status found, as recorded in telemetry.
type statusDetected struct {
	Summary   systemSummary
	DiskCount int
	// Runtimes is the value of the "Runtimes:" line.
	Runtimes string
	Browsers []BrowserInfo
}

// statusReporters produce the two forms of the status report. They are a
// seam: tests replace them with fixed reports instead of probing the host.
type statusReporters struct {
	// text streams the report to stdout.
	text func(ctx context.Context) (statusDetected, error)
	// json gathers the whole report for one document.
	json func(ctx context.Context) (output.StatusData, statusDetected)
}

// hostStatusReporters report on this host.
var hostStatusReporters = statusReporters{text: streamSystemInfo, json: gatherStatusData}

// runStatus produces the report in the format asked for. Whatever the
// format, a completed report is recorded in telemetry the same way.
func runStatus(ctx context.Context, cmd *cobra.Command, reporters statusReporters) error {
	if !jsonRequested() {
		reportStatusText(ctx, reporters.text)
		return nil
	}

	data, detected := reporters.json(ctx)
	if err := context.Cause(ctx); err != nil {
		// Interrupted: half a report is worse than none.
		return fmt.Errorf("%w: %w", errInterrupted, err)
	}
	if err := emitJSON(cmd, outputschema.KindStatus, &data); err != nil {
		return err
	}
	recordStatusTelemetry(ctx, detected)
	return nil
}

// reportStatusText prints the text report and records what it found.
func reportStatusText(ctx context.Context, report func(ctx context.Context) (statusDetected, error)) {
	detected, err := report(ctx)
	if err != nil {
		// Interrupted, or stdout went away: there is nobody to report to.
		telemetry.Logger.DebugContext(ctx, "status.incomplete", "error", err.Error())
		return
	}
	recordStatusTelemetry(ctx, detected)
}

func init() {
	// Inherited by every status subcommand.
	addOutputFlag(StatusCmd.PersistentFlags())
	StatusCmd.PersistentFlags().BoolVar(&refreshUpdates, refreshFlagName, false,
		"Ignore the cached update checks (outdated package counts, newest upstream versions) and ask again")
}

// systemSummary holds the one-line facts shown at the top of `allbctl status`.
type systemSummary struct {
	User     string
	Hostname string
	OS       string
	Shell    string
	Terminal string
	Memory   string
	Hardware string

	// The parts OS and Memory are rendered from, for the JSON output.
	// Empty or zero when unknown.
	Platform        string
	PlatformVersion string
	MemoryBytes     uint64
}

// gatherSystemSummary collects the one-line system facts.
func gatherSystemSummary(ctx context.Context) systemSummary {
	summary := systemSummary{
		User:     currentUserName(os.Getenv, user.Current),
		Hostname: statusUnknown,
		OS:       statusUnknown,
		Shell:    firstNonEmpty(os.Getenv("SHELL"), os.Getenv("COMSPEC"), statusUnknown),
		Terminal: detectTerminal(),
		Memory:   statusUnknown,
		Hardware: statusUnknown,
	}

	if hostname, err := os.Hostname(); err == nil {
		summary.Hostname = hostname
	}

	hostInfo, err := host.InfoWithContext(ctx)
	if err == nil {
		summary.OS = fmt.Sprintf("%s %s", hostInfo.Platform, hostInfo.PlatformVersion)
		summary.Platform, summary.PlatformVersion = hostInfo.Platform, hostInfo.PlatformVersion
	}
	if hostInfo != nil {
		// gopsutil can return partial information alongside an error.
		summary.Hardware = hardwareLabel(hostInfo.Platform, hostInfo.Hostname)
	}

	if memInfo, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		summary.Memory = formatMemoryTotal(memInfo.Total)
		summary.MemoryBytes = memInfo.Total
	}

	return summary
}

// firstNonEmpty returns the first non-empty value, or "" when all are empty.
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// hardwareLabel builds the "Hardware:" value from the platform and the
// hostname reported by the OS.
func hardwareLabel(platform, hostname string) string {
	label := statusUnknown
	if platform != "" {
		label = platform
	}
	if hostname != "" && !strings.Contains(label, hostname) {
		label = hostname + " " + label
	}
	return label
}

// formatMemoryTotal renders the total installed memory in binary gigabytes.
func formatMemoryTotal(totalBytes uint64) string {
	return fmt.Sprintf("%.1f GiB", bytesToGiB(totalBytes))
}

// currentUserName names the user running allbctl: from the environment,
// or from the account database when the environment does not say (cron,
// `env -i`, some containers). It is "" when neither knows.
func currentUserName(getenv func(string) string, lookup func() (*user.User, error)) string {
	if name := firstNonEmpty(getenv("USER"), getenv("USERNAME")); name != "" {
		return name
	}
	if account, err := lookup(); err == nil {
		return account.Username
	}
	return ""
}

// formatStatusHeader renders the user@host banner and the allbctl version
// line. An unknown user is left out rather than shown as "@host".
func formatStatusHeader(userName, hostname, version, commit string) string {
	banner := hostname
	if userName != "" {
		banner = userName + "@" + hostname
	}
	return fmt.Sprintf("%s\nallbctl %s (commit %s)\n\n", banner, version, commit)
}

// countRuntimes counts the entries of the comma-separated runtimes line.
func countRuntimes(runtimesInline string) int {
	if runtimesInline == "" {
		return 0
	}
	return len(strings.Split(runtimesInline, ","))
}

// printSystemInfo collects and prints system information in a structured format
func printSystemInfo(ctx context.Context) {
	reportStatusText(ctx, streamSystemInfo)
}

// streamSystemInfo prints the sections of the report as they become ready
// and returns what was detected along the way.
func streamSystemInfo(ctx context.Context) (statusDetected, error) {
	facts := newStatusFacts(ctx)
	if err := streamSections(ctx, os.Stdout, statusSections(facts)); err != nil {
		return statusDetected{}, err
	}
	return statusDetected{
		Summary:   facts.summary(),
		DiskCount: len(facts.disks()),
		Runtimes:  facts.runtimes(),
		Browsers:  facts.browsers(),
	}, nil
}

// statusFacts are the gathered values that several sections, or the
// telemetry record, need. Each is gathered once, by whoever asks first;
// later callers wait for and share that result.
type statusFacts struct {
	summary  func() systemSummary
	disks    func() []DiskInfo
	runtimes func() string
	browsers func() []BrowserInfo
}

// newStatusFacts prepares the shared facts without gathering any of them yet.
func newStatusFacts(ctx context.Context) *statusFacts {
	return &statusFacts{
		summary:  sync.OnceValue(func() systemSummary { return gatherSystemSummary(ctx) }),
		disks:    sync.OnceValue(func() []DiskInfo { return getDetailedDiskInfo(ctx) }),
		runtimes: sync.OnceValue(func() string { return runtimesInlineWithHints(ctx) }),
		browsers: sync.OnceValue(func() []BrowserInfo { return detectBrowsers(ctx) }),
	}
}

// statusSections lists the blocks of `allbctl status` in the order they are
// printed. Every block gathers independently of the others, so they are all
// started together (see streamSections); only the order of this list decides
// where a block appears.
func statusSections(facts *statusFacts) []statusSection {
	return []statusSection{
		{Name: "summary", Render: func(context.Context) string { return formatSummaryHead(facts.summary()) }},
		{Name: "cpu", Render: func(ctx context.Context) string { return "CPU:\n" + formatCPUInfo(getDetailedCPUInfo(ctx)) }},
		{Name: "gpu", Render: func(ctx context.Context) string { return "GPU(s):\n" + formatGPUInfo(getDetailedGPUInfo(ctx)) }},
		{Name: "memory", Render: func(context.Context) string { return fmt.Sprintf("Memory:    %s\n", facts.summary().Memory) }},
		{Name: "disks", Render: func(ctx context.Context) string { return formatDisksSection(ctx, facts.disks()) }},
		{Name: "hardware", Render: func(context.Context) string { return fmt.Sprintf("Hardware:  %s\n", facts.summary().Hardware) }},
		{Name: "runtimes", Render: func(context.Context) string { return formatRuntimesLine(facts.runtimes()) }},
		{Name: "databases", Render: func(ctx context.Context) string { return databasesLineWithHints(ctx) + "\n" }},
		{Name: "network", Render: func(ctx context.Context) string { return renderNetworkSection(ctx) + "\n" }},
		{Name: "ports", Render: func(ctx context.Context) string { return renderPortsSummary(ctx) + "\n" }},
		{Name: "browsers", Render: func(context.Context) string { return formatBrowsersSection(facts.browsers()) }},
		{Name: "ai-agents", Render: func(ctx context.Context) string { return "AI Agents:\n" + renderAIAgents(ctx) + "\n" }},
		{Name: "package-managers", Render: func(ctx context.Context) string {
			return "Package Managers:\n" + formatPackageManagers(gatherPackageManagers(ctx)) + "\n"
		}},
		{Name: "packages", Render: func(ctx context.Context) string {
			return "Packages:\n" + formatPackageSummary(gatherPackageSummary(ctx, getDetectedPackageManagers()), "  ") + "\n"
		}},
		{Name: "cloud-native", Render: func(ctx context.Context) string { return cloudNativeSummary(ctx) + "\n" }},
		{Name: "projects", Render: func(ctx context.Context) string {
			return formatProjectsInline(gatherProjects(ctx), defaultRecentProjects)
		}},
	}
}

// formatSummaryHead renders the banner and the one-line facts that open the
// status output (there is no "Host:" header).
func formatSummaryHead(summary systemSummary) string {
	return formatStatusHeader(summary.User, summary.Hostname, Version, Commit) +
		fmt.Sprintf("OS:        %s\n", summary.OS) +
		fmt.Sprintf("Hostname:  %s\n", summary.Hostname) +
		fmt.Sprintf("Shell:     %s\n", summary.Shell) +
		fmt.Sprintf("Terminal:  %s\n", summary.Terminal)
}

// formatRuntimesLine renders the "Runtimes:" line, or "" when no runtime
// was detected.
func formatRuntimesLine(runtimesInline string) string {
	if runtimesInline == "" {
		return ""
	}
	return fmt.Sprintf("Runtimes:  %s\n", runtimesInline)
}

// runtimesInlineWithHints is detectRuntimesInline with the update look-ups
// made concurrently.
func runtimesInlineWithHints(ctx context.Context) string {
	runtimes := detectRuntimes(ctx)
	return withConcurrentUpdateHints(ctx, func(describe func(name, version string) string) string {
		return formatRuntimesInline(runtimes, describe)
	})
}

// databasesLineWithHints renders the "Databases:" line (see
// formatDatabaseStatusLine) with the update look-ups made concurrently.
func databasesLineWithHints(ctx context.Context) string {
	databases := detectAllDatabases(ctx)
	return withConcurrentUpdateHints(ctx, func(describe func(name, version string) string) string {
		return formatDatabaseStatusLine(databases, describe)
	})
}

// recordStatusTelemetry emits the wide structured log and the span attributes
// describing what the status command detected.
func recordStatusTelemetry(ctx context.Context, detected statusDetected) {
	summary := detected.Summary
	runtimeCount := countRuntimes(detected.Runtimes)
	browserNames := make([]string, 0, len(detected.Browsers))
	for _, b := range detected.Browsers {
		browserNames = append(browserNames, b.Name)
	}
	telemetry.Logger.InfoContext(ctx, "status.system_info",
		"os", summary.OS,
		"hostname", summary.Hostname,
		"shell", summary.Shell,
		"terminal", summary.Terminal,
		"memory", summary.Memory,
		"disk_count", detected.DiskCount,
		"runtimes_count", runtimeCount,
		"runtimes", detected.Runtimes,
		"browsers", browserNames,
	)
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("os", summary.OS),
		attribute.String("hostname", summary.Hostname),
		attribute.Int("disk_count", detected.DiskCount),
		attribute.Int("runtime_count", runtimeCount),
		attribute.Int("browser_count", len(detected.Browsers)),
	)
}
