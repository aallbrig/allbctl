package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// statusUnknown is shown wherever a value could not be determined.
const statusUnknown = "Unknown"

// StatusCmd represents status command
var StatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Display system information (like neofetch)",
	Run: func(cmd *cobra.Command, _ []string) {
		ctx := commandContext(cmd)
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.printSystemInfo",
			trace.WithAttributes(attribute.String("command", "status")),
		)
		defer span.End()
		printSystemInfo(ctx)
	},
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
}

// gatherSystemSummary collects the one-line system facts.
func gatherSystemSummary(ctx context.Context) systemSummary {
	summary := systemSummary{
		User:     firstNonEmpty(os.Getenv("USER"), os.Getenv("USERNAME")),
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
	}
	if hostInfo != nil {
		// gopsutil can return partial information alongside an error.
		summary.Hardware = hardwareLabel(hostInfo.Platform, hostInfo.Hostname)
	}

	if memInfo, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		summary.Memory = formatMemoryTotal(memInfo.Total)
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

// formatMemoryTotal renders the total installed memory.
func formatMemoryTotal(totalBytes uint64) string {
	return fmt.Sprintf("%.1f GiB", float64(totalBytes)/1e9)
}

// formatStatusHeader renders the user@host banner and the allbctl version line.
func formatStatusHeader(user, hostname, version, commit string) string {
	return fmt.Sprintf("%s@%s\nallbctl %s (commit %s)\n\n", user, hostname, version, commit)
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
	facts := newStatusFacts(ctx)
	if err := streamSections(ctx, os.Stdout, statusSections(facts)); err != nil {
		// Interrupted, or stdout went away: there is nobody to report to.
		telemetry.Logger.DebugContext(ctx, "status.incomplete", "error", err.Error())
		return
	}
	recordStatusTelemetry(ctx, facts.summary(), len(facts.disks()), facts.runtimes(), facts.browsers())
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
			return "Packages:\n" + formatPackageSummary(ctx, startPackageSummary(ctx)) + "\n"
		}},
		{Name: "cloud-native", Render: func(ctx context.Context) string { return renderCloudNativeSummary(ctx) + "\n" }},
		{Name: "projects", Render: renderProjectsInline},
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
// PrintDatabaseSummaryForStatus) with the update look-ups made concurrently.
func databasesLineWithHints(ctx context.Context) string {
	databases := detectAllDatabases(ctx)
	return withConcurrentUpdateHints(ctx, func(describe func(name, version string) string) string {
		return formatDatabaseStatusLine(databases, describe)
	})
}

// formatPackageSummary waits for the package counts and renders one row per
// manager that has packages, in detection order: the text
// PackageSummaryFuture.PrintResults prints. It gives up waiting once ctx is
// cancelled.
func formatPackageSummary(ctx context.Context, future *PackageSummaryFuture) string {
	if future == nil {
		return "  No package managers detected\n"
	}

	results := make(map[string]PackageResult, len(future.managers))
	for range future.managers {
		select {
		case result := <-future.resultChan:
			results[result.Manager] = result
		case <-ctx.Done():
			return ""
		}
	}

	var b strings.Builder
	for _, manager := range future.managers {
		if result := results[manager]; result.Count > 0 {
			b.WriteString("  " + formatPackageCount(manager, result.Count, result.UpdateCount) + "\n")
		}
	}
	return b.String()
}

// renderCloudNativeSummary gathers the cloud CLIs and renders the "Cloud
// Native:" block, or "" when none is installed. It is the returning form of
// printCloudNativeSummary, telemetry included.
func renderCloudNativeSummary(ctx context.Context) string {
	clis := detectCloudCLIs(ctx)

	cliNames := make([]string, 0, len(clis))
	for _, cli := range clis {
		cliNames = append(cliNames, cli.Name)
	}
	if len(clis) == 0 {
		telemetry.Logger.InfoContext(ctx, "status.cloud-native", "cli_count", 0)
		return ""
	}
	telemetry.Logger.InfoContext(ctx, "status.cloud-native", "cli_count", len(clis), "clis", cliNames)
	trace.SpanFromContext(ctx).SetAttributes(
		attribute.Int("cloud_native.cli_count", len(clis)),
		attribute.StringSlice("cloud_native.clis", cliNames),
	)
	return formatCloudNativeSummary(clis)
}

// statusProjectsLimit is how many recently touched projects status lists.
const statusProjectsLimit = 5

// renderProjectsInline gathers the git repositories under ~/src and renders
// the "Projects:" block, or "" when there are none. It is the returning form
// of printProjectsInline with a limit of statusProjectsLimit.
func renderProjectsInline(ctx context.Context) string {
	repos, _ := srcRepos(ctx)
	if len(repos) == 0 {
		return ""
	}
	return formatProjectsInline(len(repos), getReposByModTime(ctx, repos))
}

// formatProjectsInline renders the project totals and the most recently
// touched repositories. repoInfos is sorted most recent first.
func formatProjectsInline(total int, repoInfos []RepoInfo) string {
	var b strings.Builder
	// Format: "Projects: 4 total (2 dirty)"
	if dirtyCount := countDirtyRepos(repoInfos); dirtyCount > 0 {
		fmt.Fprintf(&b, "Projects: %d total (%d dirty)\n", total, dirtyCount)
	} else {
		fmt.Fprintf(&b, "Projects: %d total\n", total)
	}

	shown := repoInfos[:min(len(repoInfos), statusProjectsLimit)]
	fmt.Fprintf(&b, "  Last %d recently touched:\n", len(shown))
	pathWidth, remoteWidth := repoColumnWidths(shown)
	for _, repo := range shown {
		b.WriteString("    " + formatRepoRow(repo, pathWidth, remoteWidth, true) + "\n")
	}
	return b.String()
}

// recordStatusTelemetry emits the wide structured log and the span attributes
// describing what the status command detected.
func recordStatusTelemetry(ctx context.Context, summary systemSummary, diskCount int, runtimesInline string, browsers []BrowserInfo) {
	runtimeCount := countRuntimes(runtimesInline)
	browserNames := make([]string, 0, len(browsers))
	for _, b := range browsers {
		browserNames = append(browserNames, b.Name)
	}
	telemetry.Logger.InfoContext(ctx, "status.system_info",
		"os", summary.OS,
		"hostname", summary.Hostname,
		"shell", summary.Shell,
		"terminal", summary.Terminal,
		"memory", summary.Memory,
		"disk_count", diskCount,
		"runtimes_count", runtimeCount,
		"runtimes", runtimesInline,
		"browsers", browserNames,
	)
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("os", summary.OS),
		attribute.String("hostname", summary.Hostname),
		attribute.Int("disk_count", diskCount),
		attribute.Int("runtime_count", runtimeCount),
		attribute.Int("browser_count", len(browsers)),
	)
}
