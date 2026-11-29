//go:build windows

package cmd

import (
	"net"
	"testing"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// explainPowerShellFailure reruns script and logs everything PowerShell
// printed, since powershellOutput only reports that it failed.
func explainPowerShellFailure(t *testing.T, script string) {
	t.Helper()
	out, err := proc.CombinedOutput(t.Context(), powershellExecutable(), "-NoProfile", "-NonInteractive", "-Command", script)
	t.Logf("powershell: %v\n%s", err, out)
}

// The PowerShell scripts below are otherwise only tested against sample
// output. These tests run them for real on a Windows host (the windows leg
// of CI), so that a script PowerShell rejects, or output the decoders
// cannot read, fails a build instead of silently falling back.

func Test_Live_NetRouteScript_YieldsTheDefaultGateway(t *testing.T) {
	requireHostProbes(t)

	out, ok := powershellOutput(t.Context(), netRouteScript)
	if !ok {
		explainPowerShellFailure(t, netRouteScript)
		t.Fatal("PowerShell rejected netRouteScript")
	}
	if _, err := decodePowerShellJSON[netRoute](out); err != nil {
		t.Fatalf("netRouteScript output does not decode: %v\n%s", err, out)
	}

	gateway, found := parseNetRouteGateway(out)
	if !found {
		t.Skipf("this host has no default route with a gateway:\n%s", out)
	}
	if net.ParseIP(gateway) == nil {
		t.Errorf("gateway %q is not an IP address", gateway)
	}
}

func Test_Live_Win32Processor_ReportsCores(t *testing.T) {
	requireHostProbes(t)

	out, ok := cimInstancesJSON(t.Context(), "Win32_Processor", "Name", "NumberOfCores", "NumberOfLogicalProcessors")
	if !ok {
		t.Fatal("PowerShell rejected the Win32_Processor query")
	}
	processors, err := decodePowerShellJSON[windowsProcessor](out)
	if err != nil {
		t.Fatalf("Win32_Processor output does not decode: %v\n%s", err, out)
	}
	if len(processors) == 0 {
		t.Fatalf("no processors in:\n%s", out)
	}
	for _, processor := range processors {
		if processor.NumberOfCores < 1 || processor.NumberOfLogicalProcessors < processor.NumberOfCores {
			t.Errorf("implausible processor %+v", processor)
		}
	}
}

func Test_Live_Win32VideoController_Decodes(t *testing.T) {
	requireHostProbes(t)

	out, ok := cimInstancesJSON(t.Context(), videoControllerClass, videoControllerName, videoControllerRAM, videoControllerDriver)
	if !ok {
		t.Fatal("PowerShell rejected the Win32_VideoController query")
	}
	// A headless host may have no controller; what matters is that
	// whatever PowerShell printed decodes without being dropped.
	controllers := parsePowerShellVideoControllers(out)
	if len(nonEmptyLines(out)) > 0 && len(controllers) == 0 {
		t.Errorf("video controllers were printed but none decoded:\n%s", out)
	}
}

func Test_Live_RegistryGPUMemoryScript_Runs(t *testing.T) {
	requireHostProbes(t)

	out, ok := powershellOutput(t.Context(), registryGPUMemoryScript)
	if !ok {
		explainPowerShellFailure(t, registryGPUMemoryScript)
		t.Fatal("PowerShell rejected registryGPUMemoryScript")
	}
	// Virtual display adapters record no memory size, so an empty result
	// is fine; decoding must not panic on whatever is there.
	_ = parseRegistryGPUMemory(out)
}

func Test_Live_WindowsGPUInfo_NeverReportsTheCappedFigure(t *testing.T) {
	requireHostProbes(t)

	for _, gpu := range getWindowsGPUInfo(t.Context()) {
		if gpu.Memory == "4095 MiB" {
			t.Errorf("GPU %q reports the 32-bit ceiling as its memory", gpu.Name)
		}
	}
}

func Test_Live_Win32ComputerSystem_NamesTheMachine(t *testing.T) {
	requireHostProbes(t)

	out, ok := cimInstancesJSON(t.Context(), computerSystemClass, computerSystemManufacturer, computerSystemModel)
	if !ok {
		explainPowerShellFailure(t, cimQueryScript(computerSystemClass, computerSystemManufacturer, computerSystemModel))
		t.Fatal("PowerShell rejected the Win32_ComputerSystem query")
	}
	systems, err := decodePowerShellJSON[windowsComputerSystem](out)
	if err != nil {
		t.Fatalf("Win32_ComputerSystem output does not decode: %v\n%s", err, out)
	}
	if len(systems) != 1 {
		t.Fatalf("got %d computer systems, want exactly one:\n%s", len(systems), out)
	}

	// Every Windows host, virtual ones included, names a manufacturer or a
	// model, even if only with a firmware placeholder.
	if systems[0].Manufacturer == "" && systems[0].Model == "" {
		t.Errorf("Win32_ComputerSystem names neither a manufacturer nor a model:\n%s", out)
	}
	t.Logf("hardware: %s", parseWindowsComputerSystem(out).label())
}

func Test_Live_GatherHardware_OnWindows(t *testing.T) {
	requireHostProbes(t)

	// Whatever the machine reports, the label is never empty and never the
	// raw JSON.
	label := gatherHardware(t.Context()).label()
	if label == "" || label[0] == '{' || label[0] == '[' {
		t.Errorf("hardware label = %q", label)
	}
}
