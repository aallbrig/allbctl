package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/shirou/gopsutil/v4/disk"
)

// mounts renders partitions as "device on mountpoint", for comparison.
func mounts(partitions []disk.PartitionStat) []string {
	out := make([]string, 0, len(partitions))
	for _, partition := range partitions {
		out = append(out, partition.Device+" on "+partition.Mountpoint)
	}
	return out
}

func apfs(device, mountpoint string, opts ...string) disk.PartitionStat {
	return disk.PartitionStat{Device: device, Mountpoint: mountpoint, Fstype: "apfs", Opts: opts}
}

func Test_SelectDiskPartitions(t *testing.T) {
	// The mount table of an Apple Silicon Mac: one APFS container (disk3)
	// carries the system, data, VM, preboot and update volumes, a second
	// (disk1) the firmware's own volumes, and a simulator runtime is a
	// mounted disk image (disk5).
	appleSilicon := []disk.PartitionStat{
		apfs("/dev/disk3s1s1", "/", "ro"),
		{Device: "devfs", Mountpoint: "/dev", Fstype: "devfs", Opts: []string{"nobrowse"}},
		apfs("/dev/disk3s6", "/System/Volumes/VM", "nobrowse"),
		apfs("/dev/disk3s2", "/System/Volumes/Preboot", "nobrowse"),
		apfs("/dev/disk3s4", "/System/Volumes/Update", "nobrowse"),
		apfs("/dev/disk1s2", "/System/Volumes/xarts", "nobrowse"),
		apfs("/dev/disk1s1", "/System/Volumes/iSCPreboot", "nobrowse"),
		apfs("/dev/disk1s3", "/System/Volumes/Hardware", "nobrowse"),
		apfs("/dev/disk3s5", "/System/Volumes/Data", "nobrowse"),
		{Device: "map auto_home", Mountpoint: "/System/Volumes/Data/home", Fstype: "autofs", Opts: []string{"nobrowse"}},
		apfs("/dev/disk3s1", "/System/Volumes/Update/mnt1", "nobrowse"),
		apfs("/dev/disk5s1", "/Library/Developer/CoreSimulator/Volumes/iOS_21A328", "ro", "nobrowse"),
	}

	// Ubuntu desktop: snaps are squashfs images on loop devices, /home is a
	// second disk, and a container runtime adds overlay and tmpfs mounts.
	ubuntu := []disk.PartitionStat{
		{Device: "sysfs", Mountpoint: "/sys", Fstype: "sysfs"},
		{Device: "proc", Mountpoint: "/proc", Fstype: "proc"},
		{Device: "udev", Mountpoint: "/dev", Fstype: "devtmpfs"},
		{Device: "tmpfs", Mountpoint: "/run", Fstype: "tmpfs"},
		{Device: "/dev/nvme0n1p2", Mountpoint: "/", Fstype: "ext4"},
		{Device: "tmpfs", Mountpoint: "/dev/shm", Fstype: "tmpfs"},
		{Device: "tmpfs", Mountpoint: "/tmp", Fstype: "tmpfs"},
		{Device: "/dev/loop0", Mountpoint: "/snap/core22/1621", Fstype: "squashfs"},
		{Device: "/dev/loop1", Mountpoint: "/snap/firefox/5134", Fstype: "squashfs"},
		{Device: "/dev/nvme0n1p1", Mountpoint: "/boot/efi", Fstype: "vfat"},
		{Device: "/dev/sda1", Mountpoint: "/home", Fstype: "ext4"},
		{Device: "/dev/nvme0n1p2", Mountpoint: "/var/lib/docker", Fstype: "ext4", Opts: []string{"bind"}},
		{Device: "overlay", Mountpoint: "/var/lib/docker/overlay2/0123abcd/merged", Fstype: "overlay"},
		{Device: "tmpfs", Mountpoint: "/run/user/1000", Fstype: "tmpfs"},
		{Device: "portal", Mountpoint: "/run/user/1000/doc", Fstype: "fuse.portal"},
	}

	tests := []struct {
		name       string
		goos       string
		partitions []disk.PartitionStat
		// fileMounts are the mountpoints that are regular files.
		fileMounts []string
		want       []string
	}{
		{
			name:       "macOS lists an APFS container once, at /",
			goos:       goosDarwin,
			partitions: appleSilicon,
			want:       []string{"/dev/disk3s1s1 on /"},
		},
		{
			name: "macOS falls back to the data volume when / is not in the table",
			goos: goosDarwin,
			partitions: []disk.PartitionStat{
				apfs("/dev/disk3s6", "/System/Volumes/VM", "nobrowse"),
				apfs("/dev/disk3s5", "/System/Volumes/Data", "nobrowse"),
			},
			want: []string{"/dev/disk3s5 on /System/Volumes/Data"},
		},
		{
			name: "macOS keeps external drives, one row per container",
			goos: goosDarwin,
			partitions: []disk.PartitionStat{
				apfs("/dev/disk3s1s1", "/", "ro"),
				apfs("/dev/disk3s5", "/System/Volumes/Data", "nobrowse"),
				apfs("/dev/disk7s2", "/Volumes/Backup"),
				apfs("/dev/disk7s3", "/Volumes/Backup Archive"),
				{Device: "/dev/disk8s1", Mountpoint: "/Volumes/USB", Fstype: "exfat"},
				{Device: "//guest@nas.example.test/share", Mountpoint: "/Volumes/share", Fstype: "smbfs"},
			},
			want: []string{
				"/dev/disk3s1s1 on /",
				"/dev/disk7s2 on /Volumes/Backup",
				"/dev/disk8s1 on /Volumes/USB",
				"//guest@nas.example.test/share on /Volumes/share",
			},
		},
		{
			name:       "Linux drops pseudo filesystems, snaps and bind mounts",
			goos:       goosLinux,
			partitions: ubuntu,
			want: []string{
				"/dev/nvme0n1p2 on /",
				"/dev/nvme0n1p1 on /boot/efi",
				"/dev/sda1 on /home",
			},
		},
		{
			name: "Linux prefers / over an earlier mount of the same device",
			goos: goosLinux,
			partitions: []disk.PartitionStat{
				{Device: "/dev/sdc", Mountpoint: "/mnt/wslg/distro", Fstype: "ext4"},
				{Device: "/dev/sdc", Mountpoint: "/", Fstype: "ext4"},
				{Device: "C:\\", Mountpoint: "/mnt/c", Fstype: "9p"},
			},
			want: []string{"/dev/sdc on /", "C:\\ on /mnt/c"},
		},
		{
			name: "Linux lists a btrfs filesystem once, at its shortest mount",
			goos: goosLinux,
			partitions: []disk.PartitionStat{
				{Device: "/dev/sdb2", Mountpoint: "/srv/data/snapshots", Fstype: "btrfs"},
				{Device: "/dev/sdb2", Mountpoint: "/srv/data", Fstype: "btrfs"},
			},
			want: []string{"/dev/sdb2 on /srv/data"},
		},
		{
			name: "Linux keeps real mounts whose path merely starts like a system one",
			goos: goosLinux,
			partitions: []disk.PartitionStat{
				{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4"},
				{Device: "/dev/sdb1", Mountpoint: "/development", Fstype: "ext4"},
				{Device: "/dev/sdc1", Mountpoint: "/runner", Fstype: "xfs"},
			},
			want: []string{"/dev/sda1 on /", "/dev/sdb1 on /development", "/dev/sdc1 on /runner"},
		},
		{
			// Docker bind-mounts single files from the host disk into the
			// container; they are not disks of the container.
			name: "Linux container drops host files bind-mounted over /etc",
			goos: goosLinux,
			partitions: []disk.PartitionStat{
				{Device: "overlay", Mountpoint: "/", Fstype: "overlay"},
				{Device: "proc", Mountpoint: "/proc", Fstype: "proc"},
				{Device: "tmpfs", Mountpoint: "/dev", Fstype: "tmpfs"},
				{Device: "shm", Mountpoint: "/dev/shm", Fstype: "tmpfs"},
				{Device: "/dev/vda1", Mountpoint: "/etc/resolv.conf", Fstype: "ext4", Opts: []string{"bind"}},
				{Device: "/dev/vda1", Mountpoint: "/etc/hostname", Fstype: "ext4", Opts: []string{"bind"}},
				{Device: "/dev/vda1", Mountpoint: "/etc/hosts", Fstype: "ext4", Opts: []string{"bind"}},
			},
			fileMounts: []string{"/etc/resolv.conf", "/etc/hostname", "/etc/hosts"},
			want:       nil,
		},
		{
			name: "Linux container keeps a volume next to bind-mounted files",
			goos: goosLinux,
			partitions: []disk.PartitionStat{
				{Device: "overlay", Mountpoint: "/", Fstype: "overlay"},
				{Device: "/dev/vda1", Mountpoint: "/etc/hosts", Fstype: "ext4", Opts: []string{"bind"}},
				{Device: "/dev/vda1", Mountpoint: "/workspace", Fstype: "ext4", Opts: []string{"bind"}},
				{Device: "/dev/vdb", Mountpoint: "/data", Fstype: "xfs"},
			},
			fileMounts: []string{"/etc/hosts"},
			want:       []string{"/dev/vda1 on /workspace", "/dev/vdb on /data"},
		},
		{
			name: "Windows lists every drive",
			goos: goosWindows,
			partitions: []disk.PartitionStat{
				{Device: "C:", Mountpoint: "C:", Fstype: "NTFS"},
				{Device: "D:", Mountpoint: "D:", Fstype: "NTFS"},
			},
			want: []string{"C: on C:", "D: on D:"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isFile := func(path string) bool { return slices.Contains(tt.fileMounts, path) }
			got := mounts(selectDiskPartitions(tt.goos, tt.partitions, isFile))
			if fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Errorf("selectDiskPartitions() =\n  %v\nwant\n  %v", got, tt.want)
			}
		})
	}
}

func Test_PhysicalStoreKey(t *testing.T) {
	tests := []struct {
		goos, device, want string
	}{
		{goosDarwin, "/dev/disk3s1s1", "/dev/disk3"},
		{goosDarwin, "/dev/disk3s5", "/dev/disk3"},
		{goosDarwin, "/dev/disk12s2", "/dev/disk12"},
		{goosDarwin, "/dev/disk3", "/dev/disk3"},
		{goosDarwin, "map auto_home", "map auto_home"},
		// Linux partitions are separate stores even on one drive.
		{goosLinux, "/dev/sda1", "/dev/sda1"},
		{goosLinux, "/dev/nvme0n1p2", "/dev/nvme0n1p2"},
		{goosWindows, "C:", "C:"},
	}
	for _, tt := range tests {
		if got := physicalStoreKey(tt.goos, tt.device); got != tt.want {
			t.Errorf("physicalStoreKey(%s, %q) = %q, want %q", tt.goos, tt.device, got, tt.want)
		}
	}
}

func Test_IsRegularFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "hosts")
	if err := os.WriteFile(file, []byte("127.0.0.1 localhost\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		path string
		want bool
	}{
		{"a file", file, true},
		{"a directory", dir, false},
		{"a missing path", filepath.Join(dir, "absent"), false},
	}
	for _, tt := range tests {
		if got := isRegularFile(tt.path); got != tt.want {
			t.Errorf("isRegularFile(%s) = %v, want %v", tt.name, got, tt.want)
		}
	}
}
