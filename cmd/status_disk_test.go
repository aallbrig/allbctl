package cmd

import (
	"testing"

	"github.com/shirou/gopsutil/v4/disk"
)

func Test_IsListedPartition(t *testing.T) {
	tests := []struct {
		name      string
		goos      string
		partition disk.PartitionStat
		want      bool
	}{
		{"root filesystem", goosLinux, disk.PartitionStat{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4"}, true},
		{"home on macOS", goosDarwin, disk.PartitionStat{Device: "/dev/disk3s5", Mountpoint: "/System/Volumes/Data", Fstype: "apfs"}, true},
		{"devfs", goosDarwin, disk.PartitionStat{Device: "devfs", Mountpoint: "/dev", Fstype: "devfs"}, false},
		{"sysfs", goosLinux, disk.PartitionStat{Device: "sysfs", Mountpoint: "/sys/kernel", Fstype: "sysfs"}, false},
		{"proc", goosLinux, disk.PartitionStat{Device: "proc", Mountpoint: "/proc", Fstype: "proc"}, false},
		{"runtime dir", goosLinux, disk.PartitionStat{Device: "tmpfs", Mountpoint: "/run/user/1000", Fstype: "tmpfs"}, false},
		{"removable drive", goosLinux, disk.PartitionStat{Device: "/dev/sdd1", Mountpoint: "/run/media/dev/USB", Fstype: "exfat"}, true},
		{"path starting like a system one", goosLinux, disk.PartitionStat{Device: "/dev/sdb1", Mountpoint: "/runner", Fstype: "xfs"}, true},
		{"overlay", goosLinux, disk.PartitionStat{Device: "overlay", Mountpoint: "/var/lib/docker/overlay2/0a/merged", Fstype: "overlay"}, false},
		{"tmpfs outside the system trees", goosLinux, disk.PartitionStat{Device: "tmpfs", Mountpoint: "/tmp", Fstype: "tmpfs"}, false},
		{"loop device", goosLinux, disk.PartitionStat{Device: "/dev/loop3", Mountpoint: "/mnt/image", Fstype: "ext4"}, false},
		{"snap mount", goosLinux, disk.PartitionStat{Device: "/var/lib/snapd/snap/core.snap", Mountpoint: "/snap/core/1", Fstype: "ext4"}, false},
		{"squashfs image", goosLinux, disk.PartitionStat{Device: "/dev/sdb1", Mountpoint: "/mnt/sq", Fstype: "squashfs"}, false},
		{"windows drive", goosWindows, disk.PartitionStat{Device: "C:", Mountpoint: "C:", Fstype: "NTFS"}, true},
		{"windows never filters", goosWindows, disk.PartitionStat{Device: "/dev/loop0", Mountpoint: "/dev", Fstype: "squashfs"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isListedPartition(tt.goos, tt.partition); got != tt.want {
				t.Errorf("isListedPartition(%s, %+v) = %v, want %v", tt.goos, tt.partition, got, tt.want)
			}
		})
	}
}

func Test_FormatDiskInfo(t *testing.T) {
	if got, want := formatDiskInfo(nil), "  No disks detected\n"; got != want {
		t.Errorf("formatDiskInfo(nil) = %q, want %q", got, want)
	}

	disks := []DiskInfo{
		{Device: "/dev/sda1", Mountpoint: "/", Filesystem: "ext4", Total: 500 << 30, Used: 125 << 30, Free: 375 << 30, UsedPercent: 25},
		{Device: "/dev/sdb1", Mountpoint: "/data", Total: 2000 << 30, Used: 1500 << 30, Free: 500 << 30, UsedPercent: 75.04},
	}
	want := "  Mount:     /\n" +
		"  Device:    /dev/sda1\n" +
		"  Type:      ext4\n" +
		"  Size:      500.0 GiB total\n" +
		"  Used:      125.0 GiB (25.0%)\n" +
		"  Free:      375.0 GiB\n" +
		"\n" +
		"  Mount:     /data\n" +
		"  Device:    /dev/sdb1\n" +
		"  Size:      2000.0 GiB total\n" +
		"  Used:      1500.0 GiB (75.0%)\n" +
		"  Free:      500.0 GiB\n"
	if got := formatDiskInfo(disks); got != want {
		t.Errorf("formatDiskInfo() =\n%s\nwant\n%s", got, want)
	}

	if got, want := formatDisksHeader(disks), "Disks:     2 total (2500.0 GiB)\n"; got != want {
		t.Errorf("formatDisksHeader() = %q, want %q", got, want)
	}
}

func Test_FormatDiskSummary(t *testing.T) {
	tests := []struct {
		count int
		total uint64
		want  string
	}{
		{0, 0, ""},
		{1, 256 << 30, "1 disk (256.0 GiB)"},
		{3, 1500 << 30, "3 disks (1500.0 GiB total)"},
		// A "1 TB" drive as sold holds 1e12 bytes, which is 931.3 GiB.
		{1, 1e12, "1 disk (931.3 GiB)"},
	}
	for _, tt := range tests {
		if got := formatDiskSummary(tt.count, tt.total); got != tt.want {
			t.Errorf("formatDiskSummary(%d, %d) = %q, want %q", tt.count, tt.total, got, tt.want)
		}
	}
}
