package cmd

import (
	"context"
	"strings"
)

// The kernel values `allbctl status` shows on macOS.
const (
	sysctlCPUBrand      = "machdep.cpu.brand_string"
	sysctlPhysicalCores = "hw.physicalcpu"
	sysctlLogicalCores  = "hw.logicalcpu"
	// The performance and the efficiency cores of Apple Silicon; an Intel
	// Mac has neither value.
	sysctlPerformanceCores = "hw.perflevel0.physicalcpu"
	sysctlEfficiencyCores  = "hw.perflevel1.physicalcpu"
	// The clock of an Intel Mac; Apple Silicon does not report one.
	sysctlCPUFrequency  = "hw.cpufrequency"
	sysctlHardwareModel = "hw.model"
)

// darwinSysctlNames lists every value the CPU and the hardware lines need,
// so that both ask with the same command line and one process answers both.
var darwinSysctlNames = []string{
	sysctlCPUBrand,
	sysctlPhysicalCores,
	sysctlLogicalCores,
	sysctlPerformanceCores,
	sysctlEfficiencyCores,
	sysctlCPUFrequency,
	sysctlHardwareModel,
}

// darwinSysctl asks sysctl for all of darwinSysctlNames at once and returns
// the values it knows, by name.
//
// The names are asked for without -n: sysctl then prints "name: value", and
// a value can be told from its neighbour when a name in between is unknown
// (every Mac lacks one or two of them). For an unknown name sysctl
// complains on standard error and exits non-zero after printing the rest,
// so the output is read whatever the exit status.
func darwinSysctl(ctx context.Context) map[string]string {
	out, err := probeOutput(ctx, "sysctl", darwinSysctlNames...)
	if err != nil && len(out) == 0 {
		return nil
	}
	return parseSysctl(string(out))
}

// parseSysctl reads the "name: value" lines sysctl prints. A name has at
// least two parts ("hw.model"); a complaint ("sysctl: unknown oid ...") is
// not a value.
func parseSysctl(output string) map[string]string {
	values := make(map[string]string)
	for line := range strings.SplitSeq(output, "\n") {
		name, value, found := strings.Cut(line, ":")
		if !found || !strings.Contains(name, ".") || strings.ContainsAny(name, " \t") {
			continue
		}
		values[name] = strings.TrimSpace(value)
	}
	return values
}
