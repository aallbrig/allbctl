package cmd

import "testing"

// bigLittleLscpuOutput has the shape lscpu prints on an eight-core
// big.LITTLE board: the per-model fields are repeated once per cluster, and
// the two performance cores of each of two clusters are reported as two
// "sockets" of two cores.
const bigLittleLscpuOutput = `Architecture:                       aarch64
  CPU op-mode(s):                   32-bit, 64-bit
  Byte Order:                       Little Endian
CPU(s):                             8
  On-line CPU(s) list:              0-7
Vendor ID:                          ARM
  Model name:                       Cortex-A55
    Model:                          0
    Thread(s) per core:             1
    Core(s) per socket:             4
    Socket(s):                      1
    Stepping:                       r2p0
    CPU(s) scaling MHz:             100%
    CPU max MHz:                    1800.0000
    CPU min MHz:                    408.0000
    BogoMIPS:                       48.00
    Flags:                          fp asimd evtstrm aes pmull sha1 sha2 crc32 atomics fphp asimdhp
  Model name:                       Cortex-A76
    Model:                          0
    Thread(s) per core:             1
    Core(s) per socket:             2
    Socket(s):                      2
    Stepping:                       r4p0
    CPU(s) scaling MHz:             68%
    CPU max MHz:                    2400.0000
    CPU min MHz:                    408.0000
    BogoMIPS:                       48.00
    Flags:                          fp asimd evtstrm aes pmull sha1 sha2 crc32 atomics fphp asimdhp
Caches (sum of all):
  L1d:                              384 KiB (8 instances)
  L1i:                              384 KiB (8 instances)
  L2:                               2.5 MiB (8 instances)
  L3:                               3 MiB (1 instance)
Vulnerabilities:
  Meltdown:                         Not affected
`

// triClusterLscpuOutput is a phone-class SoC with three kinds of core, from
// an lscpu that counts clusters instead of sockets.
const triClusterLscpuOutput = `Architecture:                       aarch64
CPU(s):                             8
  On-line CPU(s) list:              0-7
Vendor ID:                          ARM
  Model name:                       Cortex-A55
    Thread(s) per core:             1
    Core(s) per cluster:            4
    Socket(s):                      -
    Cluster(s):                     1
    CPU max MHz:                    1800.0000
  Model name:                       Cortex-A78
    Thread(s) per core:             1
    Core(s) per cluster:            3
    Socket(s):                      -
    Cluster(s):                     1
    CPU max MHz:                    2420.0000
  Model name:                       Cortex-X1
    Thread(s) per core:             1
    Core(s) per cluster:            1
    Socket(s):                      -
    Cluster(s):                     1
    CPU max MHz:                    2840.0000
`

func Test_ApplyLscpu_BigLittle(t *testing.T) {
	// What gopsutil and the Go runtime report before lscpu refines it.
	details := CPUDetails{ModelName: statusUnknown, Architecture: "arm64", LogicalCores: 8, ThreadsPerCore: 1, CoresPerSocket: 8, Sockets: 1}
	applyLscpu(&details, bigLittleLscpuOutput)
	normalizeCoreCounts(&details)

	want := CPUDetails{
		ModelName: "4x Cortex-A76 + 4x Cortex-A55", Architecture: "aarch64",
		ThreadsPerCore: 1, CoresPerSocket: 8, Sockets: 1,
		PhysicalCores: 8, LogicalCores: 8, BaseClock: "2.40 GHz",
		PCores: 4, ECores: 4, HasPECores: true,
	}
	if details != want {
		t.Errorf("applyLscpu() =\n%+v\nwant\n%+v", details, want)
	}

	wantText := "  Model:     4x Cortex-A76 + 4x Cortex-A55\n" +
		"  Arch:      aarch64\n" +
		"  Clock:     2.40 GHz\n" +
		"  Cores:     8 physical, 8 logical\n" +
		"  P-cores:   4 (performance)\n" +
		"  E-cores:   4 (efficiency)\n"
	if got := formatCPUInfo(details); got != wantText {
		t.Errorf("formatCPUInfo() =\n%s\nwant\n%s", got, wantText)
	}
}

func Test_ApplyLscpu_ThreeClusters(t *testing.T) {
	details := CPUDetails{ModelName: statusUnknown, Architecture: "arm64", LogicalCores: 8, ThreadsPerCore: 1, CoresPerSocket: 8, Sockets: 1}
	applyLscpu(&details, triClusterLscpuOutput)
	normalizeCoreCounts(&details)

	// Three kinds of core do not split into "performance" and "efficiency".
	want := CPUDetails{
		ModelName: "1x Cortex-X1 + 3x Cortex-A78 + 4x Cortex-A55", Architecture: "aarch64",
		ThreadsPerCore: 1, CoresPerSocket: 8, Sockets: 1,
		PhysicalCores: 8, LogicalCores: 8, BaseClock: "2.84 GHz",
	}
	if details != want {
		t.Errorf("applyLscpu() =\n%+v\nwant\n%+v", details, want)
	}
}

func Test_ApplyLscpu_SingleModelNamesAnUnknownCPU(t *testing.T) {
	output := "Architecture: aarch64\nCPU(s): 4\nVendor ID: ARM\n  Model name: Cortex-A72\n" +
		"    Thread(s) per core: 1\n    Core(s) per socket: 4\n    Socket(s): 1\n    CPU max MHz: 1800.0000\n"

	unknown := CPUDetails{ModelName: statusUnknown, LogicalCores: 4, ThreadsPerCore: 1, CoresPerSocket: 4, Sockets: 1}
	applyLscpu(&unknown, output)
	if unknown.ModelName != "Cortex-A72" {
		t.Errorf("model = %q, want lscpu's name when nothing better is known", unknown.ModelName)
	}

	known := CPUDetails{ModelName: "Example CPU", LogicalCores: 4, ThreadsPerCore: 1, CoresPerSocket: 4, Sockets: 1}
	applyLscpu(&known, output)
	if known.ModelName != "Example CPU" {
		t.Errorf("model = %q, want the already known name kept", known.ModelName)
	}
}

func Test_ApplyLscpu_SameModelInTwoBlocksIsMerged(t *testing.T) {
	output := "CPU(s): 8\n" +
		"  Model name: Cortex-A53\n    Thread(s) per core: 1\n    Core(s) per socket: 4\n    Socket(s): 1\n    CPU max MHz: 1400.0000\n" +
		"  Model name: Cortex-A53\n    Thread(s) per core: 1\n    Core(s) per socket: 4\n    Socket(s): 1\n    CPU max MHz: 1400.0000\n"
	details := CPUDetails{ModelName: statusUnknown, LogicalCores: 8, ThreadsPerCore: 1, CoresPerSocket: 8, Sockets: 1}
	applyLscpu(&details, output)
	normalizeCoreCounts(&details)

	if details.ModelName != "Cortex-A53" || details.PhysicalCores != 8 || details.HasPECores {
		t.Errorf("applyLscpu() = %+v, want one model with 8 cores and no P/E split", details)
	}
}
