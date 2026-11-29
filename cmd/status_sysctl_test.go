package cmd

import (
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// What `sysctl <darwinSysctlNames...>` prints on standard output. The names
// a Mac does not know are reported on standard error and left out here.
const (
	// An Apple Silicon Mac has no hw.cpufrequency.
	sampleSysctlAppleSilicon = `machdep.cpu.brand_string: Apple M3 Pro
hw.physicalcpu: 12
hw.logicalcpu: 12
hw.perflevel0.physicalcpu: 6
hw.perflevel1.physicalcpu: 6
hw.model: Mac15,7
`
	// An Intel Mac has no performance levels.
	sampleSysctlIntel = `machdep.cpu.brand_string: Intel(R) Core(TM) i7-9750H CPU @ 2.60GHz
hw.physicalcpu: 6
hw.logicalcpu: 12
hw.cpufrequency: 2600000000
hw.model: MacBookPro16,1
`
)

func TestParseSysctl(t *testing.T) {
	got := parseSysctl(sampleSysctlIntel)
	want := map[string]string{
		sysctlCPUBrand:      "Intel(R) Core(TM) i7-9750H CPU @ 2.60GHz",
		sysctlPhysicalCores: "6",
		sysctlLogicalCores:  "12",
		sysctlCPUFrequency:  "2600000000",
		sysctlHardwareModel: "MacBookPro16,1",
	}
	if !maps.Equal(got, want) {
		t.Errorf("parseSysctl() = %v, want %v", got, want)
	}

	for _, output := range []string{"", "\n", "sysctl: unknown oid 'hw.cpufrequency'\n", "no separator here\n"} {
		if got := parseSysctl(output); len(got) != 0 {
			t.Errorf("parseSysctl(%q) = %v, want nothing", output, got)
		}
	}
}

func TestApplyDarwinSysctl(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   CPUDetails
	}{
		{
			name:   "Apple Silicon: performance and efficiency cores, no clock",
			output: sampleSysctlAppleSilicon,
			want: CPUDetails{
				ModelName: "Apple M3 Pro", PhysicalCores: 12, LogicalCores: 12,
				HasPECores: true, PCores: 6, ECores: 6,
			},
		},
		{
			name:   "Intel: a clock, no core kinds",
			output: sampleSysctlIntel,
			want: CPUDetails{
				ModelName: "Intel(R) Core(TM) i7-9750H CPU @ 2.60GHz", PhysicalCores: 6, LogicalCores: 12,
				BaseClock: "2.60 GHz",
			},
		},
		{
			name:   "sysctl did not answer: what was known stays",
			output: "",
			want:   CPUDetails{ModelName: "from elsewhere", PhysicalCores: 4, LogicalCores: 8},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			details := CPUDetails{ModelName: "from elsewhere", PhysicalCores: 4, LogicalCores: 8}
			applyDarwinSysctl(&details, parseSysctl(tt.output))
			if details != tt.want {
				t.Errorf("applyDarwinSysctl() = %+v, want %+v", details, tt.want)
			}
		})
	}
}

// fakeSysctl puts a sysctl on PATH that logs its arguments, prints output
// and exits with exitCode, complaining about an unknown name when that is
// not 0, as the real one does.
func fakeSysctl(t *testing.T, output string, exitCode string) (logFile string) {
	t.Helper()
	if runtime.GOOS == goosWindows {
		t.Skip("the fake sysctl is a shell script")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	logFile = filepath.Join(dir, "calls.log")
	answer := filepath.Join(dir, "answer")
	writeTestFile(t, answer, output)
	fakeExecutable(t, dir, "sysctl", "#!/bin/sh\n"+
		"echo \"$*\" >> '"+logFile+"'\n"+
		"cat '"+answer+"'\n"+
		"[ "+exitCode+" -eq 0 ] || echo \"sysctl: unknown oid 'hw.cpufrequency'\" >&2\n"+
		"exit "+exitCode+"\n")
	return logFile
}

func TestDarwinSysctl_AsksForEveryValueWithOneProcess(t *testing.T) {
	// sysctl exits 1 on an Apple Silicon Mac: it does not know the clock.
	logFile := fakeSysctl(t, sampleSysctlAppleSilicon, "1")
	ctx := withRunMemo(t.Context())

	// The CPU section and the hardware line of one run.
	var details CPUDetails
	applyDarwinSysctl(&details, darwinSysctl(ctx))
	probes := hostHardwareProbes()
	model := probes.sysctl(ctx)[sysctlHardwareModel]

	if details.ModelName != "Apple M3 Pro" || details.PCores != 6 || details.ECores != 6 || model != "Mac15,7" {
		t.Errorf("CPU = %+v, model = %q; want what the sample says despite the exit status", details, model)
	}
	calls := readLog(t, logFile)
	if len(calls) != 1 {
		t.Fatalf("sysctl was run %d times in one run, want once: %v", len(calls), calls)
	}
	if asked := strings.Fields(calls[0]); !slices.Equal(asked, darwinSysctlNames) {
		t.Errorf("sysctl was asked for %v, want %v", asked, darwinSysctlNames)
	}
}

func TestDarwinSysctl_WithoutSysctl(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if got := darwinSysctl(t.Context()); len(got) != 0 {
		t.Errorf("darwinSysctl() without sysctl = %v, want nothing", got)
	}
	var details CPUDetails
	applyDarwinSysctl(&details, darwinSysctl(t.Context()))
	if details != (CPUDetails{}) {
		t.Errorf("applyDarwinSysctl() without sysctl = %+v, want nothing filled in", details)
	}
}

// readLog returns the lines a fake tool wrote to its call log, one per
// invocation, or nil if it was never run.
func readLog(t *testing.T, file string) []string {
	t.Helper()
	content, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(content)), "\n")
}
