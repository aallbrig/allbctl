package cmd

import (
	"reflect"
	"testing"
)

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

// modernLscpuOutput has the shape printed by util-linux 2.37 and later, which
// indents the fields that belong to a section (here, a hybrid laptop CPU).
const modernLscpuOutput = `Architecture:                         x86_64
  CPU op-mode(s):                     32-bit, 64-bit
  Address sizes:                      46 bits physical, 48 bits virtual
  Byte Order:                         Little Endian
CPU(s):                               20
  On-line CPU(s) list:                0-19
Vendor ID:                            GenuineIntel
  Model name:                         Example Core i7-0000H
    CPU family:                       6
    Model:                            154
    Thread(s) per core:               2
    Core(s) per socket:               14
    Socket(s):                        1
    Stepping:                         3
    CPU(s) scaling MHz:               21%
    CPU max MHz:                      4700.0000
    CPU min MHz:                      400.0000
    BogoMIPS:                         5376.00
    Flags:                            fpu vme de pse tsc msr pae mce cx8 apic sep mtrr
Virtualization features:
  Virtualization:                     VT-x
Caches (sum of all):
  L1d:                                544 KiB (14 instances)
  L1i:                                704 KiB (14 instances)
  L2:                                 11.5 MiB (8 instances)
  L3:                                 24 MiB (1 instance)
NUMA:
  NUMA node(s):                       1
  NUMA node0 CPU(s):                  0-19
Vulnerabilities:
  Meltdown:                           Not affected
  Spectre v1:                         Mitigation; usercopy/swapgs barriers and __user pointer sanitization
`

func Test_ApplyLscpu_IndentedFields(t *testing.T) {
	details := CPUDetails{ModelName: "Example Core i7-0000H", Architecture: "amd64", ThreadsPerCore: 1, CoresPerSocket: 20, Sockets: 1}
	applyLscpu(&details, modernLscpuOutput)
	normalizeCoreCounts(&details)

	want := CPUDetails{
		ModelName: "Example Core i7-0000H", Architecture: "x86_64",
		ThreadsPerCore: 2, CoresPerSocket: 14, Sockets: 1,
		PhysicalCores: 14, LogicalCores: 20, BaseClock: "4.70 GHz",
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
	// wmic ends lines with CR CR LF and may print blank lines around the header.
	if got, ok := wmicValue("\r\r\nNumberOfCores  \r\r\n\r\r\n8              \r\r\n\r\r\n"); !ok || got != "8" {
		t.Errorf("wmicValue(blank lines) = %q, %v; want \"8\", true", got, ok)
	}
	if _, ok := wmicValue("Name\r\r\n\r\r\n"); ok {
		t.Error("wmicValue() should not report a blank line as the value")
	}
}

func Test_ApplyWindowsProcessors(t *testing.T) {
	base := CPUDetails{ModelName: statusUnknown, ThreadsPerCore: 1, CoresPerSocket: 16, Sockets: 1, LogicalCores: 16}

	t.Run("one processor, printed by PowerShell as an object", func(t *testing.T) {
		processors, err := decodePowerShellJSON[windowsProcessor](
			`{"Name":"Example CPU @ 3.60GHz  ","NumberOfCores":8,"NumberOfLogicalProcessors":16}`)
		if err != nil {
			t.Fatalf("decodePowerShellJSON() error: %v", err)
		}
		details := base
		applyWindowsProcessors(&details, processors)
		want := CPUDetails{
			ModelName: "Example CPU @ 3.60GHz", ThreadsPerCore: 2, CoresPerSocket: 8, Sockets: 1,
			PhysicalCores: 8, LogicalCores: 16,
		}
		if details != want {
			t.Errorf("applyWindowsProcessors() = %+v, want %+v", details, want)
		}
	})

	t.Run("two sockets, printed as an array", func(t *testing.T) {
		processors, err := decodePowerShellJSON[windowsProcessor]("\r\n[\r\n" +
			`  {"Name":"Example Server CPU","NumberOfCores":12,"NumberOfLogicalProcessors":24},` + "\r\n" +
			`  {"Name":"Example Server CPU","NumberOfCores":12,"NumberOfLogicalProcessors":24}` + "\r\n]\r\n")
		if err != nil {
			t.Fatalf("decodePowerShellJSON() error: %v", err)
		}
		details := base
		applyWindowsProcessors(&details, processors)
		want := CPUDetails{
			ModelName: "Example Server CPU", ThreadsPerCore: 2, CoresPerSocket: 12, Sockets: 2,
			PhysicalCores: 24, LogicalCores: 48,
		}
		if details != want {
			t.Errorf("applyWindowsProcessors() = %+v, want %+v", details, want)
		}
	})

	t.Run("nothing reported keeps the defaults", func(t *testing.T) {
		details := base
		applyWindowsProcessors(&details, nil)
		applyWindowsProcessors(&details, []windowsProcessor{{}})
		if details != base {
			t.Errorf("applyWindowsProcessors() changed details to %+v, want %+v", details, base)
		}
	})
}

func Test_DecodePowerShellJSON(t *testing.T) {
	type item struct{ Name string }

	tests := []struct {
		name    string
		output  string
		want    []item
		wantErr bool
	}{
		{"no output means no instances", " \r\n", nil, false},
		{"single object", `{"Name":"one"}`, []item{{"one"}}, false},
		{"array", `[{"Name":"one"},{"Name":"two"}]`, []item{{"one"}, {"two"}}, false},
		{"byte order mark", "\xef\xbb\xbf" + `{"Name":"one"}`, []item{{"one"}}, false},
		{"null property", `{"Name":null}`, []item{{""}}, false},
		{"an error message is not JSON", "Get-CimInstance : Access denied", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodePowerShellJSON[item](tt.output)
			if (err != nil) != tt.wantErr {
				t.Fatalf("decodePowerShellJSON() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("decodePowerShellJSON() = %+v, want %+v", got, tt.want)
			}
		})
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
