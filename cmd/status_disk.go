package cmd

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"slices"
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

// systemMountRoots are the virtual filesystem trees of a Unix-like system.
var systemMountRoots = []string{"/dev", "/sys", "/proc", "/run"}

// isUnderAny reports whether path is one of roots or lies below one. Only
// whole path elements match: "/runner" is not under "/run".
func isUnderAny(path string, roots ...string) bool {
	for _, root := range roots {
		if path == root || strings.HasPrefix(path, root+"/") {
			return true
		}
	}
	return false
}

// removableMediaRoot is where udisks mounts removable drives on Linux; it
// lies under /run but holds real disks.
const removableMediaRoot = "/run/media"

// isSystemMountpoint reports whether mountpoint belongs to a virtual
// filesystem tree of a Unix-like system.
func isSystemMountpoint(mountpoint string) bool {
	return isUnderAny(mountpoint, systemMountRoots...) && !isUnderAny(mountpoint, removableMediaRoot)
}

// pseudoFilesystems are filesystem types that are not backed by storage of
// their own: memory, kernel interfaces, layered views and package images.
var pseudoFilesystems = map[string]bool{
	"autofs": true, "bpf": true, "cgroup": true, "cgroup2": true, "configfs": true,
	"debugfs": true, "devfs": true, "devpts": true, "devtmpfs": true, "efivarfs": true,
	"fuse.gvfsd-fuse": true, "fuse.portal": true, "fuse.snapfuse": true, "fusectl": true,
	"hugetlbfs": true, "mqueue": true, "nsfs": true, "overlay": true, "overlayfs": true,
	"proc": true, "pstore": true, "ramfs": true, "securityfs": true, "squashfs": true,
	"sysfs": true, "tmpfs": true, "tracefs": true,
}

// isImageBackedPartition reports whether the partition is a loop device or a
// snap image rather than a real disk.
func isImageBackedPartition(device, fstype string) bool {
	return strings.Contains(device, "/loop") || strings.Contains(device, "/snap") || fstype == "squashfs"
}

// isListedPartition reports whether a partition of the given operating
// system is storage worth showing in the disk listing, as opposed to a
// virtual filesystem.
func isListedPartition(goos string, partition disk.PartitionStat) bool {
	if goos == goosWindows {
		return true
	}
	return !isSystemMountpoint(partition.Mountpoint) &&
		!pseudoFilesystems[partition.Fstype] &&
		!isImageBackedPartition(partition.Device, partition.Fstype)
}

// apfsVolumeRe matches a macOS volume device such as /dev/disk3s5 or the
// snapshot /dev/disk3s1s1, capturing the disk (APFS container) it is on.
var apfsVolumeRe = regexp.MustCompile(`^(/dev/disk\d+)(s\d+)+$`)

// physicalStoreKey identifies the storage a device's space comes from, so
// that mounts sharing it are listed once. Every volume of a macOS APFS
// container reports the size and usage of the whole container, so there
// the store is the container; elsewhere it is the device itself.
func physicalStoreKey(goos, device string) string {
	if goos == goosDarwin {
		if match := apfsVolumeRe.FindStringSubmatch(device); match != nil {
			return match[1]
		}
	}
	return device
}

// Mount ranks: of the mounts of one store, the lowest rank is shown.
const (
	mountRankRoot = iota
	mountRankData
	mountRankUser
	mountRankInternal
)

// macOSDataVolume is where macOS mounts the volume holding user data.
const macOSDataVolume = "/System/Volumes/Data"

// macOSInternalMountRoots are where macOS mounts volumes for its own use:
// the system volume group, virtual memory and simulator runtime images.
var macOSInternalMountRoots = []string{"/System/Volumes", "/private/var", "/Library/Developer/CoreSimulator"}

// mountRank says how meaningful a mount is to the user: the root filesystem
// first, then the macOS data volume, then any other mount, and last the
// volumes macOS keeps for itself and hides from Finder.
func mountRank(goos string, partition disk.PartitionStat) int {
	switch {
	case partition.Mountpoint == "/":
		return mountRankRoot
	case goos != goosDarwin:
		return mountRankUser
	case partition.Mountpoint == macOSDataVolume:
		return mountRankData
	case slices.Contains(partition.Opts, "nobrowse"), isUnderAny(partition.Mountpoint, macOSInternalMountRoots...):
		return mountRankInternal
	default:
		return mountRankUser
	}
}

// isBetterMount reports whether candidate should represent a store instead
// of current: the more meaningful mount, and between equals the one closer
// to the root (a bind mount or subvolume is mounted below its filesystem).
func isBetterMount(goos string, candidate, current disk.PartitionStat) bool {
	candidateRank, currentRank := mountRank(goos, candidate), mountRank(goos, current)
	if candidateRank != currentRank {
		return candidateRank < currentRank
	}
	return len(candidate.Mountpoint) < len(current.Mountpoint)
}

// isRegularFile reports whether path exists and is a regular file.
func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// selectDiskPartitions picks the partitions to show as disks: virtual
// filesystems are dropped and each physical store (see physicalStoreKey)
// appears once, at its most meaningful mount, in the order the stores first
// appear. Stores macOS only uses internally are dropped.
//
// A mount whose mountpoint is a single file, as isFileMount reports, is not
// a disk either: a container runtime bind-mounts /etc/hosts, /etc/hostname
// and /etc/resolv.conf from the host's disk, which the container cannot
// otherwise see.
func selectDiskPartitions(goos string, partitions []disk.PartitionStat, isFileMount func(mountpoint string) bool) []disk.PartitionStat {
	var selected []disk.PartitionStat
	position := make(map[string]int)
	for _, partition := range partitions {
		if !isListedPartition(goos, partition) || isFileMount(partition.Mountpoint) {
			continue
		}
		key := physicalStoreKey(goos, partition.Device)
		i, seen := position[key]
		switch {
		case !seen:
			position[key] = len(selected)
			selected = append(selected, partition)
		case isBetterMount(goos, partition, selected[i]):
			selected[i] = partition
		}
	}

	return slices.DeleteFunc(selected, func(partition disk.PartitionStat) bool {
		return mountRank(goos, partition) == mountRankInternal
	})
}

// getDetailedDiskInfo returns detailed information about the disks chosen
// by selectDiskPartitions.
func getDetailedDiskInfo(ctx context.Context) []DiskInfo {
	partitions, err := disk.PartitionsWithContext(ctx, false)
	if err != nil {
		return nil
	}

	var disks []DiskInfo
	for _, partition := range selectDiskPartitions(runtime.GOOS, partitions, isRegularFile) {
		usage, err := disk.UsageWithContext(ctx, partition.Mountpoint)
		if err != nil || usage.Total < minRealDiskBytes {
			continue
		}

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
		store := physicalStoreKey(runtime.GOOS, partition.Device)
		if seen[store] || isSystemMountpoint(partition.Mountpoint) || isRegularFile(partition.Mountpoint) {
			continue
		}

		usage, err := disk.UsageWithContext(ctx, partition.Mountpoint)
		if err != nil {
			continue
		}

		// Each store is counted, and its space added, once.
		seen[store] = true
		diskCount++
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
