package cmd

import (
	"context"
	"fmt"
	"runtime"
	"strings"

	"github.com/shirou/gopsutil/v4/disk"
)

// minRealDiskBytes is the size below which a filesystem is assumed to be
// virtual and left out of the disk listing.
const minRealDiskBytes = 50 * bytesPerMiB

// DiskInfo holds detailed disk information
type DiskInfo struct {
	Device      string
	Mountpoint  string
	Filesystem  string
	Total       uint64
	Used        uint64
	Free        uint64
	UsedPercent float64
}

// isSystemMountpoint reports whether mountpoint belongs to a virtual
// filesystem tree of a Unix-like system.
func isSystemMountpoint(mountpoint string) bool {
	for _, prefix := range []string{"/dev", "/sys", "/proc", "/run"} {
		if strings.HasPrefix(mountpoint, prefix) {
			return true
		}
	}
	return false
}

// isImageBackedPartition reports whether the partition is a loop device or a
// snap image rather than a real disk.
func isImageBackedPartition(device, fstype string) bool {
	return strings.Contains(device, "/loop") || strings.Contains(device, "/snap") || fstype == "squashfs"
}

// isListedPartition reports whether a partition of the given operating
// system is worth showing in the disk listing.
func isListedPartition(goos string, partition disk.PartitionStat) bool {
	if goos == goosWindows {
		return true
	}
	return !isSystemMountpoint(partition.Mountpoint) && !isImageBackedPartition(partition.Device, partition.Fstype)
}

// getDetailedDiskInfo returns detailed information about all disks/partitions
func getDetailedDiskInfo(ctx context.Context) []DiskInfo {
	partitions, err := disk.PartitionsWithContext(ctx, false)
	if err != nil {
		return nil
	}

	var disks []DiskInfo
	// Track unique devices to avoid duplicates
	seen := make(map[string]bool)

	for _, partition := range partitions {
		if seen[partition.Device] || !isListedPartition(runtime.GOOS, partition) {
			continue
		}

		usage, err := disk.UsageWithContext(ctx, partition.Mountpoint)
		if err != nil || usage.Total < minRealDiskBytes {
			continue
		}

		seen[partition.Device] = true
		disks = append(disks, DiskInfo{
			Device:      partition.Device,
			Mountpoint:  partition.Mountpoint,
			Filesystem:  partition.Fstype,
			Total:       usage.Total,
			Used:        usage.Used,
			Free:        usage.Free,
			UsedPercent: usage.UsedPercent,
		})
	}

	return disks
}

// bytesPerGiB is the binary gigabyte every memory and disk size is shown
// in, so that a size and its "GiB" label always agree.
const bytesPerGiB = 1 << 30

// bytesPerMiB is the binary megabyte GPU memory is shown in.
const bytesPerMiB = 1 << 20

// bytesToGiB converts a byte count to binary gigabytes (GiB).
func bytesToGiB(bytes uint64) float64 {
	return float64(bytes) / bytesPerGiB
}

// formatDiskInfo renders detailed disk information, one block per disk.
func formatDiskInfo(disks []DiskInfo) string {
	if len(disks) == 0 {
		return "  No disks detected\n"
	}

	var b strings.Builder
	for i, d := range disks {
		if i > 0 {
			b.WriteString("\n")
		}

		// Mountpoint (or drive letter on Windows)
		fmt.Fprintf(&b, "  Mount:     %s\n", d.Mountpoint)
		fmt.Fprintf(&b, "  Device:    %s\n", d.Device)
		if d.Filesystem != "" {
			fmt.Fprintf(&b, "  Type:      %s\n", d.Filesystem)
		}
		fmt.Fprintf(&b, "  Size:      %.1f GiB total\n", bytesToGiB(d.Total))
		fmt.Fprintf(&b, "  Used:      %.1f GiB (%.1f%%)\n", bytesToGiB(d.Used), d.UsedPercent)
		fmt.Fprintf(&b, "  Free:      %.1f GiB\n", bytesToGiB(d.Free))
	}
	return b.String()
}

// formatDisksHeader renders the "Disks:" line that precedes the detailed listing.
func formatDisksHeader(disks []DiskInfo) string {
	total := uint64(0)
	for _, d := range disks {
		total += d.Total
	}
	return fmt.Sprintf("Disks:     %d total (%.1f GiB)\n", len(disks), bytesToGiB(total))
}

// formatDiskSummary renders the one-line disk summary, or "" when there are
// no disks.
func formatDiskSummary(diskCount int, totalBytes uint64) string {
	switch diskCount {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("%d disk (%.1f GiB)", diskCount, bytesToGiB(totalBytes))
	}
	return fmt.Sprintf("%d disks (%.1f GiB total)", diskCount, bytesToGiB(totalBytes))
}

// getDiskInfo returns a summary string for inline display (backward compatible)
func getDiskInfo(ctx context.Context) string {
	partitions, err := disk.PartitionsWithContext(ctx, false)
	if err != nil {
		return ""
	}

	diskCount := 0
	totalSpace := uint64(0)
	seen := make(map[string]bool)

	for _, partition := range partitions {
		if isSystemMountpoint(partition.Mountpoint) {
			continue
		}

		usage, err := disk.UsageWithContext(ctx, partition.Mountpoint)
		if err != nil {
			continue
		}

		// Track unique devices
		if !seen[partition.Device] {
			seen[partition.Device] = true
			diskCount++
		}

		totalSpace += usage.Total
	}

	return formatDiskSummary(diskCount, totalSpace)
}

// formatDisksSection renders the disks part of the status output for the
// disks found by getDetailedDiskInfo.
func formatDisksSection(ctx context.Context, disks []DiskInfo) string {
	if len(disks) > 0 {
		return formatDisksHeader(disks) + formatDiskInfo(disks)
	}

	// Fall back to the one-line summary if the detailed view found nothing
	summary := getDiskInfo(ctx)
	if summary == "" {
		summary = "No disks detected"
	}
	return fmt.Sprintf("Disks:     %s\n", summary)
}
