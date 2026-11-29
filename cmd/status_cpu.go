package cmd

import (
	"cmp"
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/shirou/gopsutil/v4/cpu"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// CPUDetails holds detailed CPU information
type CPUDetails struct {
	ModelName      string
	Architecture   string
	Cores          int
	ThreadsPerCore int
	CoresPerSocket int
	Sockets        int
	PhysicalCores  int
	LogicalCores   int
	BaseClock      string
	PCores         int
	ECores         int
	HasPECores     bool
}

// getDetailedCPUInfo gathers detailed CPU information from multiple sources
func getDetailedCPUInfo(ctx context.Context) CPUDetails {
	details := CPUDetails{
		ModelName:      statusUnknown,
		Architecture:   runtime.GOARCH,
		LogicalCores:   runtime.NumCPU(),
		ThreadsPerCore: 1,
		CoresPerSocket: runtime.NumCPU(),
		Sockets:        1,
	}

	// Try to get CPU info from gopsutil
	cpuInfo, err := cpu.InfoWithContext(ctx)
	if err == nil && len(cpuInfo) > 0 {
		details.ModelName = cpuInfo[0].ModelName
		if cpuInfo[0].Mhz > 0 {
			details.BaseClock = formatClockGHz(cpuInfo[0].Mhz / 1000.0)
		}
	}

	// Refine with the operating system's own tooling
	switch runtime.GOOS {
	case goosLinux:
		if out, err := proc.Output(ctx, "lscpu"); err == nil {
			applyLscpu(&details, string(out))
		}
	case goosDarwin:
		applyDarwinSysctl(ctx, &details)
	case goosWindows:
		applyWindowsCPU(ctx, &details)
	}

	normalizeCoreCounts(&details)
	return details
}

// formatClockGHz renders a clock frequency given in GHz.
func formatClockGHz(ghz float64) string {
	return fmt.Sprintf("%.2f GHz", ghz)
}

// scanInt stores the integer that s starts with in dst. dst keeps its value
// when s does not start with an integer.
func scanInt(s string, dst *int) {
	var value int
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d", &value); err == nil {
		*dst = value
	}
}

// scanFloat returns the number that s starts with, or 0 when there is none.
func scanFloat(s string) float64 {
	var value float64
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%f", &value); err != nil {
		return 0
	}
	return value
}

// lscpuCluster is one group of identical cores in `lscpu` output. A CPU
// with a single kind of core has one; a big.LITTLE ARM CPU repeats the
// per-model fields once for each kind. A zero field was not reported.
type lscpuCluster struct {
	Model          string
	ThreadsPerCore int
	CoresPerSocket int
	Sockets        int
	// lscpu counts clusters instead of sockets on some ARM systems.
	CoresPerCluster int
	Clusters        int
	MaxMHz          float64
}

// cores is the number of physical cores in the cluster, or 0 when lscpu
// did not report it.
func (c lscpuCluster) cores() int {
	if c.CoresPerCluster > 0 {
		return c.CoresPerCluster * max(c.Clusters, 1)
	}
	return c.CoresPerSocket * max(c.Sockets, 1)
}

// lscpuReport is what applyLscpu reads from `lscpu` output.
type lscpuReport struct {
	Architecture string
	LogicalCores int
	Clusters     []lscpuCluster
}

// parseLscpu parses the output of `lscpu`.
func parseLscpu(output string) lscpuReport {
	report := lscpuReport{Clusters: []lscpuCluster{{}}}
	for line := range strings.SplitSeq(output, "\n") {
		key, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		// util-linux 2.37 and later indents the fields of a section, so the
		// key is matched without its leading whitespace.
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)

		switch key {
		case "Architecture":
			report.Architecture = value
		case "CPU(s)":
			scanInt(value, &report.LogicalCores)
		case "Model name":
			// Older versions print the model after the core counts; only a
			// second model starts a new cluster.
			if report.Clusters[len(report.Clusters)-1].Model != "" {
				report.Clusters = append(report.Clusters, lscpuCluster{})
			}
			report.Clusters[len(report.Clusters)-1].Model = value
		default:
			setLscpuClusterField(&report.Clusters[len(report.Clusters)-1], key, value)
		}
	}
	return report
}

// setLscpuClusterField stores one per-cluster field. A value that is not a
// number (lscpu prints "-" for an unknown count) leaves the field unset.
func setLscpuClusterField(cluster *lscpuCluster, key, value string) {
	switch key {
	case "Thread(s) per core":
		scanInt(value, &cluster.ThreadsPerCore)
	case "Core(s) per socket":
		scanInt(value, &cluster.CoresPerSocket)
	case "Socket(s)":
		scanInt(value, &cluster.Sockets)
	case "Core(s) per cluster":
		scanInt(value, &cluster.CoresPerCluster)
	case "Cluster(s)":
		scanInt(value, &cluster.Clusters)
	case "CPU max MHz":
		cluster.MaxMHz = scanFloat(value)
	}
}

// mergeLscpuClusters adds up the clusters that have the same model and
// returns one entry per model, fastest first.
func mergeLscpuClusters(clusters []lscpuCluster) []lscpuCluster {
	var merged []lscpuCluster
	for _, cluster := range clusters {
		i := slices.IndexFunc(merged, func(m lscpuCluster) bool { return m.Model == cluster.Model })
		if i < 0 {
			merged = append(merged, lscpuCluster{
				Model:          cluster.Model,
				ThreadsPerCore: cluster.ThreadsPerCore,
				CoresPerSocket: cluster.cores(),
				Sockets:        1,
				MaxMHz:         cluster.MaxMHz,
			})
			continue
		}
		merged[i].CoresPerSocket += cluster.cores()
		merged[i].ThreadsPerCore = max(merged[i].ThreadsPerCore, cluster.ThreadsPerCore)
		merged[i].MaxMHz = max(merged[i].MaxMHz, cluster.MaxMHz)
	}

	slices.SortStableFunc(merged, func(a, b lscpuCluster) int { return cmp.Compare(b.MaxMHz, a.MaxMHz) })
	return merged
}

// applyLscpu refines details with the output of `lscpu`.
func applyLscpu(details *CPUDetails, output string) {
	report := parseLscpu(output)
	if report.Architecture != "" {
		details.Architecture = report.Architecture
	}
	if report.LogicalCores > 0 {
		details.LogicalCores = report.LogicalCores
	}

	if len(report.Clusters) == 1 {
		applyLscpuCluster(details, report.Clusters[0])
		return
	}
	applyLscpuClusters(details, mergeLscpuClusters(report.Clusters))
}

// applyLscpuCluster refines details for a CPU with one kind of core.
// Values lscpu did not report are left as they were.
func applyLscpuCluster(details *CPUDetails, cluster lscpuCluster) {
	if cluster.Model != "" && (details.ModelName == "" || details.ModelName == statusUnknown) {
		details.ModelName = cluster.Model
	}
	if cluster.ThreadsPerCore > 0 {
		details.ThreadsPerCore = cluster.ThreadsPerCore
	}
	if cluster.CoresPerCluster > 0 {
		details.CoresPerSocket = cluster.cores()
	}
	if cluster.CoresPerSocket > 0 {
		details.CoresPerSocket = cluster.CoresPerSocket
	}
	if cluster.Sockets > 0 {
		details.Sockets = cluster.Sockets
	}
	if cluster.MaxMHz > 0 {
		details.BaseClock = formatClockGHz(cluster.MaxMHz / 1000.0)
	}
}

// applyLscpuClusters refines details for a CPU with several kinds of core
// (clusters holds one entry per model, fastest first). The last cluster's
// counts must not stand for the whole CPU: the cores are added up, the
// clock is the fastest cluster's, and the model names every kind of core,
// as in "4x Cortex-A76 + 4x Cortex-A55".
func applyLscpuClusters(details *CPUDetails, clusters []lscpuCluster) {
	physical := 0
	names := make([]string, 0, len(clusters))
	for _, cluster := range clusters {
		physical += cluster.cores()
		names = append(names, fmt.Sprintf("%dx %s", cluster.cores(), cluster.Model))
		details.ThreadsPerCore = max(details.ThreadsPerCore, cluster.ThreadsPerCore)
	}
	if physical == 0 {
		// No core counts at all: nothing better than the defaults.
		return
	}

	details.PhysicalCores = physical
	details.Sockets = 1
	details.CoresPerSocket = physical
	if fastest := clusters[0].MaxMHz; fastest > 0 {
		details.BaseClock = formatClockGHz(fastest / 1000.0)
	}

	if len(clusters) == 1 {
		// Several clusters of the same core.
		if details.ModelName == "" || details.ModelName == statusUnknown {
			details.ModelName = clusters[0].Model
		}
		return
	}
	details.ModelName = strings.Join(names, " + ")

	// Exactly two kinds of core, one faster: performance and efficiency.
	if len(clusters) == 2 && clusters[0].MaxMHz > clusters[1].MaxMHz {
		details.PCores, details.ECores, details.HasPECores = clusters[0].cores(), clusters[1].cores(), true
	}
}

// applyDarwinSysctl refines details with macOS sysctl values.
func applyDarwinSysctl(ctx context.Context, details *CPUDetails) {
	sysctl := func(name string) (string, bool) {
		out, err := proc.OutputString(ctx, "sysctl", "-n", name)
		return out, err == nil
	}

	if model, ok := sysctl("machdep.cpu.brand_string"); ok {
		details.ModelName = model
	}
	if value, ok := sysctl("hw.physicalcpu"); ok {
		scanInt(value, &details.PhysicalCores)
	}
	if value, ok := sysctl("hw.logicalcpu"); ok {
		scanInt(value, &details.LogicalCores)
	}

	// P and E core counts (Apple Silicon)
	if value, ok := sysctl("hw.perflevel0.physicalcpu"); ok {
		scanInt(value, &details.PCores)
		details.HasPECores = true
	}
	if value, ok := sysctl("hw.perflevel1.physicalcpu"); ok {
		scanInt(value, &details.ECores)
		details.HasPECores = true
	}

	if value, ok := sysctl("hw.cpufrequency"); ok {
		if hz := scanFloat(value); hz > 0 {
			details.BaseClock = formatClockGHz(hz / 1e9)
		}
	}
}

// windowsProcessor is one Win32_Processor instance (one CPU socket) as
// PowerShell prints it.
type windowsProcessor struct {
	Name                      string
	NumberOfCores             int
	NumberOfLogicalProcessors int
}

// applyWindowsCPU refines details on Windows: through PowerShell where
// possible, and through wmic (removed from current Windows 11 builds) only
// when PowerShell gave no answer.
func applyWindowsCPU(ctx context.Context, details *CPUDetails) {
	out, ok := cimInstancesJSON(ctx, "Win32_Processor", "Name", "NumberOfCores", "NumberOfLogicalProcessors")
	if ok {
		if processors, err := decodePowerShellJSON[windowsProcessor](out); err == nil && len(processors) > 0 {
			applyWindowsProcessors(details, processors)
			return
		}
	}
	applyWindowsWmic(ctx, details)
}

// applyWindowsProcessors refines details with the processors (sockets)
// reported by Win32_Processor. Values a processor does not report are left
// as they were.
func applyWindowsProcessors(details *CPUDetails, processors []windowsProcessor) {
	physical, logical := 0, 0
	for _, processor := range processors {
		physical += processor.NumberOfCores
		logical += processor.NumberOfLogicalProcessors
	}
	if len(processors) == 0 || physical <= 0 {
		return
	}

	if name := strings.TrimSpace(processors[0].Name); name != "" {
		details.ModelName = name
	}
	details.Sockets = len(processors)
	details.CoresPerSocket = physical / len(processors)
	details.PhysicalCores = physical
	if logical >= physical {
		details.LogicalCores = logical
		details.ThreadsPerCore = logical / physical
	}
}

// wmicValue returns the value of `wmic <alias> get <property>` output: the
// first non-blank line after the property-name header.
func wmicValue(output string) (string, bool) {
	lines := nonEmptyLines(output)
	if len(lines) < 2 {
		return "", false
	}
	return lines[1], true
}

// applyWindowsWmic refines details with `wmic cpu` properties.
func applyWindowsWmic(ctx context.Context, details *CPUDetails) {
	wmic := func(property string) (string, bool) {
		out, err := proc.Output(ctx, wmicBin, "cpu", "get", property)
		if err != nil {
			return "", false
		}
		return wmicValue(string(out))
	}

	if model, ok := wmic("Name"); ok {
		details.ModelName = model
	}
	if value, ok := wmic("NumberOfCores"); ok {
		scanInt(value, &details.PhysicalCores)
	}
	if value, ok := wmic("NumberOfLogicalProcessors"); ok {
		scanInt(value, &details.LogicalCores)
	}
}

// normalizeCoreCounts derives the physical core count when no tool reported
// it and keeps the logical count at least as large as the physical one.
func normalizeCoreCounts(details *CPUDetails) {
	if details.PhysicalCores == 0 {
		details.PhysicalCores = details.CoresPerSocket * details.Sockets
	}
	if details.LogicalCores < details.PhysicalCores {
		details.LogicalCores = details.PhysicalCores
	}
}

// formatCPUInfo renders detailed CPU information.
func formatCPUInfo(details CPUDetails) string {
	var b strings.Builder
	fmt.Fprintf(&b, "  Model:     %s\n", details.ModelName)
	fmt.Fprintf(&b, "  Arch:      %s\n", details.Architecture)

	if details.BaseClock != "" {
		fmt.Fprintf(&b, "  Clock:     %s\n", details.BaseClock)
	}

	// Show physical vs logical cores
	if details.PhysicalCores > 0 && details.LogicalCores > 0 {
		fmt.Fprintf(&b, "  Cores:     %d physical, %d logical", details.PhysicalCores, details.LogicalCores)
		if details.ThreadsPerCore > 1 {
			fmt.Fprintf(&b, " (%d threads/core)", details.ThreadsPerCore)
		}
		b.WriteString("\n")
	} else {
		fmt.Fprintf(&b, "  Cores:     %d\n", details.LogicalCores)
	}

	// Show P/E core breakdown if available (Apple Silicon, big.LITTLE ARM)
	if details.HasPECores && (details.PCores > 0 || details.ECores > 0) {
		fmt.Fprintf(&b, "  P-cores:   %d (performance)\n", details.PCores)
		fmt.Fprintf(&b, "  E-cores:   %d (efficiency)\n", details.ECores)
	}

	// Show socket/core organization if multiple sockets or meaningful
	if details.Sockets > 1 || (details.CoresPerSocket > 0 && details.CoresPerSocket != details.PhysicalCores) {
		fmt.Fprintf(&b, "  Layout:    %s\n", formatCPULayout(details.Sockets, details.CoresPerSocket))
	}

	return b.String()
}

// formatCPULayout renders "2 sockets, 4 cores per socket".
func formatCPULayout(sockets, coresPerSocket int) string {
	return fmt.Sprintf("%s, %s per socket", quantity(sockets, "socket"), quantity(coresPerSocket, "core"))
}
