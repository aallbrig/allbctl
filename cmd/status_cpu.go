package cmd

import (
	"context"
	"fmt"
	"runtime"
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

// applyLscpu refines details with the output of `lscpu`.
func applyLscpu(details *CPUDetails, output string) {
	for line := range strings.SplitSeq(output, "\n") {
		key, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}

		// util-linux 2.37 and later indents the fields of a section, so the
		// key is matched without its leading whitespace.
		switch strings.TrimSpace(key) {
		case "Architecture":
			details.Architecture = strings.TrimSpace(value)
		case "Thread(s) per core":
			scanInt(value, &details.ThreadsPerCore)
		case "Core(s) per socket":
			scanInt(value, &details.CoresPerSocket)
		case "Socket(s)":
			scanInt(value, &details.Sockets)
		case "CPU(s)":
			scanInt(value, &details.LogicalCores)
		case "CPU max MHz":
			if mhz := scanFloat(value); mhz > 0 {
				details.BaseClock = formatClockGHz(mhz / 1000.0)
			}
		}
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

	// Show P/E core breakdown if available (Apple Silicon)
	if details.HasPECores && (details.PCores > 0 || details.ECores > 0) {
		fmt.Fprintf(&b, "  P-cores:   %d (performance)\n", details.PCores)
		fmt.Fprintf(&b, "  E-cores:   %d (efficiency)\n", details.ECores)
	}

	// Show socket/core organization if multiple sockets or meaningful
	if details.Sockets > 1 || (details.CoresPerSocket > 0 && details.CoresPerSocket != details.PhysicalCores) {
		fmt.Fprintf(&b, "  Layout:    %d socket(s), %d core(s) per socket\n", details.Sockets, details.CoresPerSocket)
	}

	return b.String()
}

// printCPUInfo prints detailed CPU information
func printCPUInfo(details CPUDetails) {
	fmt.Print(formatCPUInfo(details))
}
