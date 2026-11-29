package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"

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
	// Start package detection early (runs in background)
	packagesFuture := startPackageSummary(ctx)

	summary := gatherSystemSummary(ctx)
	fmt.Print(formatStatusHeader(summary.User, summary.Hostname, Version, Commit))

	cpuDetails := getDetailedCPUInfo(ctx)
	gpuDetails := getDetailedGPUInfo(ctx)

	// Print system information (no "Host:" header)
	fmt.Printf("OS:        %s\n", summary.OS)
	fmt.Printf("Hostname:  %s\n", summary.Hostname)
	fmt.Printf("Shell:     %s\n", summary.Shell)
	fmt.Printf("Terminal:  %s\n", summary.Terminal)
	fmt.Printf("CPU:\n")
	printCPUInfo(cpuDetails)
	fmt.Printf("GPU(s):\n")
	printGPUInfo(gpuDetails)
	fmt.Printf("Memory:    %s\n", summary.Memory)

	disks := printDisksSection(ctx)

	fmt.Printf("Hardware:  %s\n", summary.Hardware)

	// Runtimes (using shared function)
	runtimesInline := detectRuntimesInline(ctx)
	if runtimesInline != "" {
		fmt.Printf("Runtimes:  %s\n", runtimesInline)
	}

	// Databases summary
	PrintDatabaseSummaryForStatus(ctx)
	fmt.Println()

	printNetworkInfo(ctx)
	fmt.Println()

	printPortsSummary(ctx)
	fmt.Println()

	browsers := detectBrowsers(ctx)
	if len(browsers) > 0 {
		fmt.Println("Browsers:")
		printBrowsers(browsers)
		fmt.Println()
	}

	fmt.Println("AI Agents:")
	printAIAgents(ctx, detectAIAgents(ctx))
	fmt.Println()

	fmt.Println("Package Managers:")
	printPackageManagers(gatherPackageManagers(ctx))
	fmt.Println()

	// Packages section - wait for background detection to complete
	fmt.Println("Packages:")
	packagesFuture.PrintResults()
	fmt.Println()

	printCloudNativeForStatus(ctx)

	printProjectsInline(ctx, 5)

	recordStatusTelemetry(ctx, summary, len(disks), runtimesInline, browsers)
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
