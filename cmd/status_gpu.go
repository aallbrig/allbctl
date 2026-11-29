package cmd

import (
	"context"
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// GPU vendor names reported by detectVendor.
const (
	gpuVendorNvidia    = "NVIDIA"
	gpuVendorAMD       = "AMD"
	gpuVendorIntel     = "Intel"
	gpuVendorApple     = "Apple"
	gpuVendorMicrosoft = "Microsoft"
)

// nvidiaSmiQuery lists the nvidia-smi fields read by parseNvidiaSmiGPUs, in order.
const nvidiaSmiQuery = "name,memory.total,driver_version,compute_cap,clocks.current.graphics,clocks.current.memory"

// atiWordRegex matches ATI as a whole word, so that words like "Corporation"
// are not mistaken for the vendor.
var atiWordRegex = regexp.MustCompile(`\bati\b`)

// GPUInfo holds detailed GPU information
type GPUInfo struct {
	Name          string
	Vendor        string
	Memory        string
	Driver        string
	ComputeCap    string
	ClockGraphics string
	ClockMemory   string
}

// getDetailedGPUInfo gathers detailed GPU information from multiple sources
func getDetailedGPUInfo(ctx context.Context) []GPUInfo {
	// Try nvidia-smi first for NVIDIA GPUs
	var nvidiaGPUs []GPUInfo
	if exists("nvidia-smi") {
		nvidiaGPUs = getNvidiaGPUInfo(ctx)
	}

	// Always run platform-specific detection to find all GPUs (e.g., integrated Intel GPUs)
	return mergeGPUs(nvidiaGPUs, getPlatformGPUInfo(ctx))
}

// getPlatformGPUInfo lists GPUs with the operating system's own tooling.
func getPlatformGPUInfo(ctx context.Context) []GPUInfo {
	switch runtime.GOOS {
	case goosLinux:
		return getLinuxGPUInfo(ctx)
	case goosDarwin:
		return getMacGPUInfo(ctx)
	case goosWindows:
		return getWindowsGPUInfo(ctx)
	}
	return nil
}

// mergeGPUs appends the platform-detected GPUs to those reported by
// nvidia-smi, dropping duplicates (by name) and, when nvidia-smi already
// reported NVIDIA GPUs, the platform's less detailed NVIDIA entries.
func mergeGPUs(nvidiaGPUs, platformGPUs []GPUInfo) []GPUInfo {
	gpus := append([]GPUInfo(nil), nvidiaGPUs...)

	hasNvidiaFromSmi := false
	seen := make(map[string]bool, len(gpus))
	for _, gpu := range gpus {
		seen[gpu.Name] = true
		if gpu.Vendor == gpuVendorNvidia {
			hasNvidiaFromSmi = true
		}
	}

	for _, gpu := range platformGPUs {
		if hasNvidiaFromSmi && gpu.Vendor == gpuVendorNvidia {
			continue
		}
		if seen[gpu.Name] {
			continue
		}
		seen[gpu.Name] = true
		gpus = append(gpus, gpu)
	}

	return gpus
}

// getNvidiaGPUInfo gets GPU information from nvidia-smi
func getNvidiaGPUInfo(ctx context.Context) []GPUInfo {
	out, err := proc.Output(ctx, "nvidia-smi", "--query-gpu="+nvidiaSmiQuery, "--format=csv,noheader,nounits")
	if err != nil {
		return nil
	}
	return parseNvidiaSmiGPUs(string(out))
}

// parseNvidiaSmiGPUs parses `nvidia-smi --query-gpu=... --format=csv,noheader,nounits`.
func parseNvidiaSmiGPUs(output string) []GPUInfo {
	var gpus []GPUInfo
	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		fields := strings.Split(line, ",")
		if len(fields) < 6 {
			continue
		}
		gpus = append(gpus, GPUInfo{
			Name:          strings.TrimSpace(fields[0]),
			Vendor:        gpuVendorNvidia,
			Memory:        strings.TrimSpace(fields[1]) + " MiB",
			Driver:        strings.TrimSpace(fields[2]),
			ComputeCap:    strings.TrimSpace(fields[3]),
			ClockGraphics: strings.TrimSpace(fields[4]) + " MHz",
			ClockMemory:   strings.TrimSpace(fields[5]) + " MHz",
		})
	}
	return gpus
}

// getLinuxGPUInfo gets GPU information on Linux using lspci
func getLinuxGPUInfo(ctx context.Context) []GPUInfo {
	out, err := proc.Output(ctx, "lspci")
	if err != nil {
		return nil
	}
	return parseLspciGPUs(string(out))
}

// parseLspciGPUs picks the display controllers out of `lspci` output, e.g.
// "00:08.0 VGA compatible controller: Vendor Name Device Name".
func parseLspciGPUs(output string) []GPUInfo {
	var gpus []GPUInfo
	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		if !containsAny(strings.ToLower(line), "vga", "3d controller") {
			continue
		}

		parts := strings.SplitN(line, ":", 3)
		if len(parts) < 3 {
			continue
		}
		name := strings.TrimSpace(parts[2])
		gpus = append(gpus, GPUInfo{Name: name, Vendor: detectVendor(name)})
	}
	return gpus
}

// getMacGPUInfo gets GPU information on macOS
func getMacGPUInfo(ctx context.Context) []GPUInfo {
	out, err := proc.Output(ctx, "system_profiler", "SPDisplaysDataType")
	if err != nil {
		return nil
	}
	return parseSystemProfilerGPUs(string(out))
}

// parseSystemProfilerGPUs parses `system_profiler SPDisplaysDataType`: every
// "Chipset Model:" line starts a GPU and a following VRAM line sets its memory.
func parseSystemProfilerGPUs(output string) []GPUInfo {
	var gpus []GPUInfo
	for line := range strings.SplitSeq(output, "\n") {
		_, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)

		switch {
		case strings.Contains(line, "Chipset Model:"):
			gpus = append(gpus, GPUInfo{Name: value, Vendor: detectVendor(value)})
		case len(gpus) == 0:
			// Not inside a GPU block yet.
		case containsAny(line, "VRAM (Total):", "VRAM (Dynamic, Max):"):
			gpus[len(gpus)-1].Memory = value
		}
	}
	return gpus
}

// getWindowsGPUInfo gets GPU information on Windows
func getWindowsGPUInfo(ctx context.Context) []GPUInfo {
	out, err := proc.Output(ctx, "wmic", "path", "win32_VideoController", "get", "Name,AdapterRAM,DriverVersion", "/format:csv")
	if err != nil {
		return nil
	}
	return parseWmicGPUs(string(out))
}

// parseWmicGPUs parses the CSV printed by
// `wmic path win32_VideoController get Name,AdapterRAM,DriverVersion /format:csv`.
// The first line is skipped as the header; the remaining rows are read as
// Node,AdapterRAM,Name[,DriverVersion].
func parseWmicGPUs(output string) []GPUInfo {
	var gpus []GPUInfo
	for i, line := range strings.Split(output, "\n") {
		// Skip header and empty lines
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		if gpu, ok := parseWmicGPULine(line); ok {
			gpus = append(gpus, gpu)
		}
	}
	return gpus
}

// parseWmicGPULine parses one CSV row of the wmic video controller listing.
func parseWmicGPULine(line string) (GPUInfo, bool) {
	fields := strings.Split(line, ",")
	if len(fields) < 3 {
		return GPUInfo{}, false
	}

	name := strings.TrimSpace(fields[2])
	if name == "" || strings.HasPrefix(strings.ToLower(name), "name") {
		return GPUInfo{}, false
	}

	gpu := GPUInfo{Name: name, Vendor: detectVendor(name)}
	if ramBytes, err := strconv.ParseInt(strings.TrimSpace(fields[1]), 10, 64); err == nil && ramBytes > 0 {
		gpu.Memory = fmt.Sprintf("%.0f MB", float64(ramBytes)/1024/1024)
	}
	if len(fields) >= 4 && fields[3] != "" {
		gpu.Driver = strings.TrimSpace(fields[3])
	}
	return gpu, true
}

// containsAny reports whether s contains at least one of substrs.
func containsAny(s string, substrs ...string) bool {
	for _, substr := range substrs {
		if strings.Contains(s, substr) {
			return true
		}
	}
	return false
}

// isAMDName reports whether a lower-cased GPU name belongs to AMD, including
// ATI, which is now part of AMD.
func isAMDName(nameLower string) bool {
	if strings.Contains(nameLower, "radeon") {
		return true
	}
	if strings.Contains(nameLower, "amd") && !strings.Contains(nameLower, "amdahl") {
		return true
	}
	return strings.Contains(nameLower, "ati technologies") || atiWordRegex.MatchString(nameLower)
}

// detectVendor detects GPU vendor from the name
func detectVendor(name string) string {
	nameLower := strings.ToLower(name)

	// Order matters - check more specific patterns first
	switch {
	case containsAny(nameLower, "nvidia", "geforce", "quadro", "tesla"):
		return gpuVendorNvidia
	case isAMDName(nameLower):
		return gpuVendorAMD
	case strings.Contains(nameLower, "intel"):
		return gpuVendorIntel
	case strings.Contains(nameLower, "apple"):
		return gpuVendorApple
	case containsAny(nameLower, "microsoft", "hyper-v"):
		return gpuVendorMicrosoft
	}
	return statusUnknown
}

// formatGPUInfo renders detailed GPU information, one block per GPU.
func formatGPUInfo(gpus []GPUInfo) string {
	if len(gpus) == 0 {
		return "  Unavailable\n"
	}

	var b strings.Builder
	for i, gpu := range gpus {
		if i > 0 {
			b.WriteString("\n")
		}
		vendor := gpu.Vendor
		if vendor == statusUnknown {
			vendor = ""
		}

		fmt.Fprintf(&b, "  Name:      %s\n", gpu.Name)
		writeIfSet(&b, "  Vendor:    %s\n", vendor)
		writeIfSet(&b, "  Memory:    %s\n", gpu.Memory)
		writeIfSet(&b, "  Driver:    %s\n", gpu.Driver)
		writeIfSet(&b, "  Compute:   %s\n", gpu.ComputeCap)
		writeIfSet(&b, "  Clock:     %s (graphics)\n", gpu.ClockGraphics)
		writeIfSet(&b, "  Clock Mem: %s (memory)\n", gpu.ClockMemory)
	}
	return b.String()
}

// writeIfSet writes format with value unless value is empty.
func writeIfSet(b *strings.Builder, format, value string) {
	if value != "" {
		fmt.Fprintf(b, format, value)
	}
}

// printGPUInfo prints detailed GPU information
func printGPUInfo(gpus []GPUInfo) {
	fmt.Print(formatGPUInfo(gpus))
}
