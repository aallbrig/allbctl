package cmd

import "testing"

func Test_ApplyLscpu(t *testing.T) {
	output := `Architecture:        x86_64
CPU op-mode(s):      32-bit, 64-bit
CPU(s):              16
On-line CPU(s) list: 0-15
Thread(s) per core:  2
Core(s) per socket:  4
Socket(s):           2
Model name:          Example CPU @ 3.60GHz
CPU max MHz:         4500.0000
CPU min MHz:         800.0000
`
	details := CPUDetails{ModelName: "Example CPU", Architecture: "amd64", ThreadsPerCore: 1, CoresPerSocket: 16, Sockets: 1}
	applyLscpu(&details, output)
	normalizeCoreCounts(&details)

	want := CPUDetails{
		ModelName: "Example CPU", Architecture: "x86_64",
		ThreadsPerCore: 2, CoresPerSocket: 4, Sockets: 2,
		PhysicalCores: 8, LogicalCores: 16, BaseClock: "4.50 GHz",
	}
	if details != want {
		t.Errorf("applyLscpu() = %+v, want %+v", details, want)
	}
}

func Test_ApplyLscpu_KeepsDefaultsOnUnparsableValues(t *testing.T) {
	details := CPUDetails{ThreadsPerCore: 1, CoresPerSocket: 8, Sockets: 1, LogicalCores: 8, BaseClock: "2.00 GHz"}
	before := details

	applyLscpu(&details, "Socket(s): -\nCPU(s): n/a\nCPU max MHz: unknown\nno separator here\n")

	if details != before {
		t.Errorf("applyLscpu() changed details to %+v, want %+v", details, before)
	}
}

func Test_ScanHelpers(t *testing.T) {
	value := 7
	scanInt(" 12 ", &value)
	if value != 12 {
		t.Errorf("scanInt parsed %d, want 12", value)
	}
	scanInt("abc", &value)
	if value != 12 {
		t.Errorf("scanInt overwrote the value with %d on unparsable input", value)
	}

	if got := scanFloat(" 3600.5 "); got != 3600.5 {
		t.Errorf("scanFloat() = %v, want 3600.5", got)
	}
	if got := scanFloat("fast"); got != 0 {
		t.Errorf("scanFloat(unparsable) = %v, want 0", got)
	}
}

func Test_WmicValue(t *testing.T) {
	if got, ok := wmicValue("Name\r\nExample CPU @ 3.60GHz  \r\n\r\n"); !ok || got != "Example CPU @ 3.60GHz" {
		t.Errorf("wmicValue() = %q, %v", got, ok)
	}
	if _, ok := wmicValue("Name"); ok {
		t.Error("wmicValue() should not report a value when only the header is present")
	}
}

func Test_NormalizeCoreCounts(t *testing.T) {
	tests := []struct {
		name         string
		in           CPUDetails
		wantPhysical int
		wantLogical  int
	}{
		{"derives physical from sockets", CPUDetails{CoresPerSocket: 4, Sockets: 2, LogicalCores: 16}, 8, 16},
		{"keeps reported physical", CPUDetails{PhysicalCores: 6, CoresPerSocket: 12, Sockets: 1, LogicalCores: 12}, 6, 12},
		{"raises logical to physical", CPUDetails{PhysicalCores: 8, LogicalCores: 4}, 8, 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			details := tt.in
			normalizeCoreCounts(&details)
			if details.PhysicalCores != tt.wantPhysical || details.LogicalCores != tt.wantLogical {
				t.Errorf("got %d physical / %d logical, want %d / %d",
					details.PhysicalCores, details.LogicalCores, tt.wantPhysical, tt.wantLogical)
			}
		})
	}
}

func Test_FormatCPUInfo(t *testing.T) {
	tests := []struct {
		name string
		in   CPUDetails
		want string
	}{
		{
			name: "hyper-threaded, multi-socket",
			in: CPUDetails{
				ModelName: "Example CPU", Architecture: "x86_64", BaseClock: "3.50 GHz",
				PhysicalCores: 8, LogicalCores: 16, ThreadsPerCore: 2, Sockets: 2, CoresPerSocket: 4,
			},
			want: "  Model:     Example CPU\n" +
				"  Arch:      x86_64\n" +
				"  Clock:     3.50 GHz\n" +
				"  Cores:     8 physical, 16 logical (2 threads/core)\n" +
				"  Layout:    2 socket(s), 4 core(s) per socket\n",
		},
		{
			name: "performance and efficiency cores",
			in: CPUDetails{
				ModelName: "Example SoC", Architecture: "arm64",
				PhysicalCores: 10, LogicalCores: 10, ThreadsPerCore: 1, Sockets: 1, CoresPerSocket: 10,
				HasPECores: true, PCores: 8, ECores: 2,
			},
			want: "  Model:     Example SoC\n" +
				"  Arch:      arm64\n" +
				"  Cores:     10 physical, 10 logical\n" +
				"  P-cores:   8 (performance)\n" +
				"  E-cores:   2 (efficiency)\n",
		},
		{
			name: "only a logical count",
			in:   CPUDetails{ModelName: statusUnknown, Architecture: "riscv64", LogicalCores: 0, Sockets: 1},
			want: "  Model:     Unknown\n" +
				"  Arch:      riscv64\n" +
				"  Cores:     0\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatCPUInfo(tt.in); got != tt.want {
				t.Errorf("formatCPUInfo() =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}
