package cmd

import (
	"context"
	"strconv"
	"strings"
	"sync"

	"github.com/aallbrig/allbctl/pkg/output"
)

// gatherStatusData gathers the full report. Like the text output, every
// section is gathered at the same time; unlike it, nothing is written until
// all of them are done, because a JSON document cannot be streamed in parts.
// It also returns what the text output records in telemetry.
func gatherStatusData(ctx context.Context) (output.StatusData, statusDetected) {
	var data output.StatusData
	var detected statusDetected
	// The sections share the answers of the commands they have in common.
	ctx = withRunMemo(ctx)

	// Each function fills fields no other one touches.
	sections := []func(){
		func() {
			var hardware hardwareInfo
			var wg sync.WaitGroup
			wg.Go(func() { hardware = gatherHardware(ctx) })
			detected.Summary = gatherSystemSummary(ctx)
			wg.Wait()
			data.System, data.Memory = systemData(detected.Summary, hardware), memoryData(detected.Summary)
		},
		func() { data.CPU = cpuData(getDetailedCPUInfo(ctx)) },
		func() { data.GPUs = gpusData(getDetailedGPUInfo(ctx)) },
		func() {
			disks := getDetailedDiskInfo(ctx)
			data.Disks, detected.DiskCount = disksData(disks), len(disks)
		},
		func() {
			probed, updates := probeRuntimesWithUpdates(ctx)
			data.Runtimes, detected.Runtimes = runtimesData(probed, updates), runtimesInlineWithUpdates(probed, updates)
		},
		func() { data.Databases = gatherAllDatabasesData(ctx) },
		func() { data.Network = gatherNetworkData(ctx) },
		func() { data.Ports = portsData(gatherListeningPorts(ctx)) },
		func() {
			detected.Browsers = detectBrowsers(ctx)
			data.Browsers = browsersData(detected.Browsers)
		},
		func() { data.AIAgents = gatherAIAgentsData(ctx) },
		func() { data.PackageManagers = gatherPackageManagersData(ctx) },
		func() { data.Packages = gatherAllPackagesData(ctx) },
		func() { data.CloudNative = gatherCloudNativeData(ctx) },
		func() { data.Projects = gatherProjectsData(ctx, projectsQuery{Mode: projectsModeAll}) },
	}

	var wg sync.WaitGroup
	for _, gather := range sections {
		wg.Go(gather)
	}
	wg.Wait()
	return data, detected
}

// gatherAllDatabasesData reports on every known database, without detail.
func gatherAllDatabasesData(ctx context.Context) output.DatabasesData {
	// Only naming a database can fail.
	data, err := gatherDatabasesData(ctx, "", false)
	if err != nil {
		return output.DatabasesData{}
	}
	return data
}

// gatherAllPackagesData reports on every package manager, without listings.
func gatherAllPackagesData(ctx context.Context) output.PackagesData {
	// Only naming a manager can fail.
	data, err := gatherPackagesData(ctx, "", false)
	if err != nil {
		return output.PackagesData{}
	}
	return data
}

// systemData converts the one-line system facts and the machine's identity.
func systemData(summary systemSummary, hardware hardwareInfo) output.SystemInfo {
	return output.SystemInfo{
		User:            knownString(summary.User),
		Hostname:        knownString(summary.Hostname),
		Platform:        knownString(summary.Platform),
		PlatformVersion: knownString(summary.PlatformVersion),
		Shell:           knownString(summary.Shell),
		Terminal:        knownString(summary.Terminal),
		Hardware:        knownString(hardware.label()),
		HardwareVendor:  output.String(hardware.Vendor),
		HardwareModel:   output.String(hardware.Model),
		HardwareModelID: output.String(hardware.ModelID),
	}
}

// memoryData converts the installed memory; unknown when it reads as zero.
func memoryData(summary systemSummary) output.Memory {
	if summary.MemoryBytes == 0 {
		return output.Memory{}
	}
	total := summary.MemoryBytes
	return output.Memory{TotalBytes: &total}
}

// cpuData converts the CPU details.
func cpuData(details CPUDetails) output.CPU {
	data := output.CPU{
		Model:          knownString(details.ModelName),
		Architecture:   details.Architecture,
		ClockGHz:       leadingFloat(details.BaseClock),
		PhysicalCores:  details.PhysicalCores,
		LogicalCores:   details.LogicalCores,
		ThreadsPerCore: details.ThreadsPerCore,
		Sockets:        details.Sockets,
		CoresPerSocket: details.CoresPerSocket,
	}
	if details.HasPECores && (details.PCores > 0 || details.ECores > 0) {
		data.PerformanceCores, data.EfficiencyCores = &details.PCores, &details.ECores
	}
	return data
}

// gpusData converts the graphics adapters.
func gpusData(gpus []GPUInfo) []output.GPU {
	data := make([]output.GPU, 0, len(gpus))
	for _, gpu := range gpus {
		data = append(data, output.GPU{
			Name:              gpu.Name,
			Vendor:            knownString(gpu.Vendor),
			MemoryBytes:       memorySizeBytes(gpu.Memory),
			Driver:            output.String(gpu.Driver),
			ComputeCapability: output.String(gpu.ComputeCap),
			GraphicsClockMHz:  leadingInt(gpu.ClockGraphics),
			MemoryClockMHz:    leadingInt(gpu.ClockMemory),
		})
	}
	return data
}

// memoryUnits are the units video memory is reported in. The tools that
// say "MB" and "GB" (system_profiler) mean the binary units too.
var memoryUnits = map[string]float64{
	"kb": 1 << 10, "kib": 1 << 10,
	"mb": bytesPerMiB, "mib": bytesPerMiB,
	"gb": bytesPerGiB, "gib": bytesPerGiB,
}

// memorySizeBytes converts a size such as "8192 MiB" or "8 GB" to bytes.
// It returns nil for anything else, including the "[N/A]" nvidia-smi prints.
func memorySizeBytes(size string) *int64 {
	fields := strings.Fields(size)
	if len(fields) != 2 {
		return nil
	}
	amount, err := strconv.ParseFloat(fields[0], 64)
	unit, known := memoryUnits[strings.ToLower(fields[1])]
	if err != nil || !known || amount < 0 {
		return nil
	}
	total := int64(amount * unit)
	return &total
}

// disksData converts the disks.
func disksData(disks []DiskInfo) []output.Disk {
	data := make([]output.Disk, 0, len(disks))
	for _, d := range disks {
		data = append(data, output.Disk{
			Device:      d.Device,
			Mountpoint:  d.Mountpoint,
			Filesystem:  d.Filesystem,
			TotalBytes:  d.Total,
			UsedBytes:   d.Used,
			FreeBytes:   d.Free,
			UsedPercent: min(max(d.UsedPercent, 0), 100),
		})
	}
	return data
}

// browsersData converts the detected browsers. A browser that is installed
// but does not reveal its version has none.
func browsersData(browsers []BrowserInfo) []output.Browser {
	data := make([]output.Browser, 0, len(browsers))
	for _, browser := range browsers {
		data = append(data, output.Browser{
			Name:    browser.Name,
			Version: output.String(browser.Version, browserVersionInstalled),
		})
	}
	return data
}
