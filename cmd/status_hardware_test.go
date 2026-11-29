package cmd

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
)

func TestHardwareLabel(t *testing.T) {
	tests := []struct {
		name string
		info hardwareInfo
		want string
	}{
		{"vendor, name and identifier", hardwareInfo{Vendor: "Apple", Model: "MacBook Pro", ModelID: "Mac15,9"}, "Apple MacBook Pro (Mac15,9)"},
		{"identifier only", hardwareInfo{Vendor: "Apple", ModelID: "Mac15,9"}, "Apple Mac15,9"},
		{"vendor and name", hardwareInfo{Vendor: "Dell Inc.", Model: "XPS 13 9310"}, "Dell Inc. XPS 13 9310"},
		{"name only", hardwareInfo{Model: "Raspberry Pi 4 Model B Rev 1.4"}, "Raspberry Pi 4 Model B Rev 1.4"},
		{"vendor only", hardwareInfo{Vendor: "QEMU"}, "QEMU"},
		{
			"the vendor is not repeated when the name starts with it",
			hardwareInfo{Vendor: "Microsoft Corporation", Model: "Microsoft Surface Laptop 4"},
			"Microsoft Surface Laptop 4",
		},
		{"an identifier equal to the name is shown once", hardwareInfo{Vendor: "Acme", Model: "X1", ModelID: "X1"}, "Acme X1"},
		{"nothing known", hardwareInfo{}, statusUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.info.label(); got != tt.want {
				t.Errorf("label() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFirmwareValue(t *testing.T) {
	tests := map[string]string{
		"Dell Inc.\n":                        "Dell Inc.",
		"Raspberry Pi 4 Model B Rev 1.4\x00": "Raspberry Pi 4 Model B Rev 1.4",
		"To Be Filled By O.E.M.\n":           "",
		"System Product Name":                "",
		"Default string":                     "",
		"  ":                                 "",
		"":                                   "",
	}
	for raw, want := range tests {
		if got := firmwareValue(raw); got != want {
			t.Errorf("firmwareValue(%q) = %q, want %q", raw, got, want)
		}
	}
}

// sysfs returns a readFile over fixed file contents.
func sysfs(files map[string]string) func(string) string {
	return func(path string) string { return files[path] }
}

func TestLinuxHardware(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  hardwareInfo
		label string
	}{
		{
			name: "a laptop with a DMI table",
			files: map[string]string{
				dmiSysVendor:      "Dell Inc.\n",
				dmiProductName:    "XPS 13 9310\n",
				dmiProductVersion: "\n",
			},
			want:  hardwareInfo{Vendor: "Dell Inc.", Model: "XPS 13 9310"},
			label: "Dell Inc. XPS 13 9310",
		},
		{
			name: "Lenovo keeps the name in product_version",
			files: map[string]string{
				dmiSysVendor:      "LENOVO\n",
				dmiProductName:    "20XW00FPUS\n",
				dmiProductVersion: "ThinkPad X1 Carbon Gen 9\n",
			},
			want:  hardwareInfo{Vendor: "LENOVO", Model: "ThinkPad X1 Carbon Gen 9", ModelID: "20XW00FPUS"},
			label: "LENOVO ThinkPad X1 Carbon Gen 9 (20XW00FPUS)",
		},
		{
			name: "another vendor's product_version is a revision, not a name",
			files: map[string]string{
				dmiSysVendor:      "HP\n",
				dmiProductName:    "HP EliteBook 840 G8 Notebook PC\n",
				dmiProductVersion: "SBKPF\n",
			},
			want:  hardwareInfo{Vendor: "HP", Model: "HP EliteBook 840 G8 Notebook PC"},
			label: "HP EliteBook 840 G8 Notebook PC",
		},
		{
			name: "a self-built PC only names its mainboard",
			files: map[string]string{
				dmiSysVendor:   "To Be Filled By O.E.M.\n",
				dmiProductName: "To Be Filled By O.E.M.\n",
				dmiBoardVendor: "ASRock\n",
				dmiBoardName:   "B550M Pro4\n",
			},
			want:  hardwareInfo{Vendor: "ASRock", Model: "B550M Pro4"},
			label: "ASRock B550M Pro4",
		},
		{
			name: "a virtual machine",
			files: map[string]string{
				dmiSysVendor:   "QEMU\n",
				dmiProductName: "Standard PC (Q35 + ICH9, 2009)\n",
			},
			want:  hardwareInfo{Vendor: "QEMU", Model: "Standard PC (Q35 + ICH9, 2009)"},
			label: "QEMU Standard PC (Q35 + ICH9, 2009)",
		},
		{
			name:  "a Raspberry Pi has a device tree instead of DMI",
			files: map[string]string{"/proc/device-tree/model": "Raspberry Pi 4 Model B Rev 1.4\x00"},
			want:  hardwareInfo{Model: "Raspberry Pi 4 Model B Rev 1.4"},
			label: "Raspberry Pi 4 Model B Rev 1.4",
		},
		{
			name:  "the device tree is also under /sys/firmware",
			files: map[string]string{"/sys/firmware/devicetree/base/model": "Example Board Rev A\x00"},
			want:  hardwareInfo{Model: "Example Board Rev A"},
			label: "Example Board Rev A",
		},
		{
			name:  "neither DMI nor a device tree",
			files: nil,
			want:  hardwareInfo{},
			label: statusUnknown,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := linuxHardware(sysfs(tt.files))
			if got != tt.want {
				t.Errorf("linuxHardware() = %+v, want %+v", got, tt.want)
			}
			if label := got.label(); label != tt.label {
				t.Errorf("label() = %q, want %q", label, tt.label)
			}
		})
	}
}

// sampleSystemProfilerHardware is `system_profiler SPHardwareDataType
// -json` with made-up identifiers.
const sampleSystemProfilerHardware = `{
  "SPHardwareDataType" : [
    {
      "_name" : "hardware_overview",
      "activation_lock_status" : "activation_lock_disabled",
      "boot_rom_version" : "11881.1.1",
      "chip_type" : "Apple M3 Max",
      "machine_model" : "Mac15,9",
      "machine_name" : "MacBook Pro",
      "model_number" : "Z1AF000EXLL/A",
      "number_processors" : "proc 16:12:4",
      "os_loader_version" : "11881.1.1",
      "physical_memory" : "64 GB",
      "platform_UUID" : "00000000-EXAM-PLE0-0000-000000000000",
      "provisioning_UDID" : "00000000-0000000000000000",
      "serial_number" : "EXAMPLESERIAL"
    }
  ]
}`

func TestParseSystemProfilerHardware(t *testing.T) {
	name, modelID := parseSystemProfilerHardware(sampleSystemProfilerHardware)
	if name != "MacBook Pro" || modelID != "Mac15,9" {
		t.Errorf("parseSystemProfilerHardware() = %q, %q; want MacBook Pro, Mac15,9", name, modelID)
	}

	for _, broken := range []string{"", "not json", `{"SPHardwareDataType": []}`, `{}`} {
		if name, modelID := parseSystemProfilerHardware(broken); name != "" || modelID != "" {
			t.Errorf("parseSystemProfilerHardware(%q) = %q, %q; want nothing", broken, name, modelID)
		}
	}
}

// macProbes are the probes of a Mac whose sysctl and system_profiler answer
// with the given values.
func macProbes(modelID, modelName string, profilerCalls *atomic.Int32) hardwareProbes {
	return hardwareProbes{
		goos: goosDarwin,
		output: func(_ context.Context, name string, args ...string) string {
			if name == "sysctl" && strings.Join(args, " ") == "-n hw.model" {
				return modelID
			}
			return ""
		},
		macModelName: func(context.Context, string) string {
			profilerCalls.Add(1)
			return modelName
		},
	}
}

func TestDetectHardware_Mac(t *testing.T) {
	var calls atomic.Int32

	got := detectHardware(t.Context(), macProbes("Mac15,9", "MacBook Pro", &calls))
	if want := (hardwareInfo{Vendor: "Apple", Model: "MacBook Pro", ModelID: "Mac15,9"}); got != want {
		t.Errorf("detectHardware() = %+v, want %+v", got, want)
	}
	if label := got.label(); label != "Apple MacBook Pro (Mac15,9)" {
		t.Errorf("label() = %q", label)
	}

	// system_profiler too slow or missing: the identifier alone is shown.
	got = detectHardware(t.Context(), macProbes("Mac15,9", "", &calls))
	if label := got.label(); label != "Apple Mac15,9" {
		t.Errorf("label() without a marketing name = %q, want %q", label, "Apple Mac15,9")
	}

	// Without a model identifier there is nothing to look a name up for.
	calls.Store(0)
	got = detectHardware(t.Context(), macProbes("", "MacBook Pro", &calls))
	if got != (hardwareInfo{Vendor: "Apple"}) || calls.Load() != 0 {
		t.Errorf("detectHardware() without hw.model = %+v after %d look-ups, want only the vendor and none", got, calls.Load())
	}
}

func TestParseWindowsComputerSystem(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   hardwareInfo
	}{
		{
			"one system, as PowerShell prints it",
			"\xef\xbb\xbf" + `{"Manufacturer":"Dell Inc.","Model":"XPS 15 9520"}` + "\r\n",
			hardwareInfo{Vendor: "Dell Inc.", Model: "XPS 15 9520"},
		},
		{
			"an array",
			`[{"Manufacturer":"Microsoft Corporation","Model":"Virtual Machine"}]`,
			hardwareInfo{Vendor: "Microsoft Corporation", Model: "Virtual Machine"},
		},
		{
			"firmware placeholders are dropped",
			`{"Manufacturer":"System manufacturer","Model":"System Product Name"}`,
			hardwareInfo{},
		},
		{"null properties", `{"Manufacturer":null,"Model":null}`, hardwareInfo{}},
		{"no output", "", hardwareInfo{}},
		{"not JSON", "Get-CimInstance : Access denied", hardwareInfo{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseWindowsComputerSystem(tt.output); got != tt.want {
				t.Errorf("parseWindowsComputerSystem() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDetectHardware_PicksTheProbeOfTheOperatingSystem(t *testing.T) {
	windows := hardwareProbes{
		goos:          goosWindows,
		windowsSystem: func(context.Context) string { return `{"Manufacturer":"Dell Inc.","Model":"XPS 15 9520"}` },
	}
	if got := detectHardware(t.Context(), windows).label(); got != "Dell Inc. XPS 15 9520" {
		t.Errorf("windows hardware = %q", got)
	}

	linux := hardwareProbes{
		goos:     goosLinux,
		readFile: sysfs(map[string]string{dmiSysVendor: "Dell Inc.", dmiProductName: "XPS 13 9310"}),
	}
	if got := detectHardware(t.Context(), linux).label(); got != "Dell Inc. XPS 13 9310" {
		t.Errorf("linux hardware = %q", got)
	}
}

// The "Hardware:" line used to be the host name and the operating system.
func TestHardwareIsNotTheHostnameOrThePlatform(t *testing.T) {
	requireHostProbes(t)

	summary := gatherSystemSummary(t.Context())
	label := gatherHardware(t.Context()).label()
	if label == "" {
		t.Fatal("hardware label is empty; want a description or Unknown")
	}
	if label == statusUnknown {
		t.Skip("this host does not identify its hardware")
	}
	if summary.Hostname != statusUnknown && strings.Contains(label, summary.Hostname) {
		t.Errorf("hardware %q contains the host name", label)
	}
	if summary.Platform != "" && label == summary.Platform {
		t.Errorf("hardware %q is the platform name", label)
	}
}

func TestSystemDataCarriesTheHardwareParts(t *testing.T) {
	system := systemData(systemSummary{}, hardwareInfo{Vendor: "Apple", Model: "MacBook Pro", ModelID: "Mac15,9"})
	if system.Hardware == nil || *system.Hardware != "Apple MacBook Pro (Mac15,9)" {
		t.Errorf("hardware = %v, want the one-line description", system.Hardware)
	}
	if system.HardwareVendor == nil || *system.HardwareVendor != "Apple" ||
		system.HardwareModel == nil || *system.HardwareModel != "MacBook Pro" ||
		system.HardwareModelID == nil || *system.HardwareModelID != "Mac15,9" {
		t.Errorf("hardware parts = %v, %v, %v", system.HardwareVendor, system.HardwareModel, system.HardwareModelID)
	}

	unknown := systemData(systemSummary{}, hardwareInfo{})
	if unknown.Hardware != nil || unknown.HardwareVendor != nil || unknown.HardwareModel != nil || unknown.HardwareModelID != nil {
		t.Errorf("unknown hardware = %+v, want every field null", unknown)
	}
}
