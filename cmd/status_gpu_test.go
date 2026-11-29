package cmd

import (
	"reflect"
	"testing"
)

func Test_ParseNvidiaSmiGPUs(t *testing.T) {
	output := "NVIDIA GeForce RTX 3080, 10240, 535.154.05, 8.6, 1500, 7000\n" +
		"incomplete, line\n" +
		"NVIDIA RTX A2000, 6144, 535.154.05, 8.6, 210, 405\n"

	want := []GPUInfo{
		{
			Name: "NVIDIA GeForce RTX 3080", Vendor: "NVIDIA", Memory: "10240 MiB", Driver: "535.154.05",
			ComputeCap: "8.6", ClockGraphics: "1500 MHz", ClockMemory: "7000 MHz",
		},
		{
			Name: "NVIDIA RTX A2000", Vendor: "NVIDIA", Memory: "6144 MiB", Driver: "535.154.05",
			ComputeCap: "8.6", ClockGraphics: "210 MHz", ClockMemory: "405 MHz",
		},
	}
	if got := parseNvidiaSmiGPUs(output); !reflect.DeepEqual(got, want) {
		t.Errorf("parseNvidiaSmiGPUs() = %+v, want %+v", got, want)
	}
	if got := parseNvidiaSmiGPUs(""); got != nil {
		t.Errorf("parseNvidiaSmiGPUs(\"\") = %+v, want nil", got)
	}
}

func Test_ParseLspciGPUs(t *testing.T) {
	output := "00:00.0 Host bridge: Intel Corporation Device 9a14 (rev 01)\n" +
		"00:02.0 VGA compatible controller: Intel Corporation TigerLake-LP GT2 [Iris Xe Graphics] (rev 01)\n" +
		"00:14.0 USB controller: Intel Corporation Tiger Lake-LP USB 3.2 Gen 2x1 xHCI Host Controller\n" +
		"01:00.0 3D controller: NVIDIA Corporation GP108M [GeForce MX330] (rev a1)\n" +
		"02:00.0 vga without the expected separators\n"

	want := []GPUInfo{
		{Name: "Intel Corporation TigerLake-LP GT2 [Iris Xe Graphics] (rev 01)", Vendor: "Intel"},
		{Name: "NVIDIA Corporation GP108M [GeForce MX330] (rev a1)", Vendor: "NVIDIA"},
	}
	if got := parseLspciGPUs(output); !reflect.DeepEqual(got, want) {
		t.Errorf("parseLspciGPUs() = %+v, want %+v", got, want)
	}
}

func Test_ParseSystemProfilerGPUs(t *testing.T) {
	output := `Graphics/Displays:

    Intel UHD Graphics 630:

      Chipset Model: Intel UHD Graphics 630
      Type: GPU
      VRAM (Dynamic, Max): 1536 MB
      Vendor: Intel

    Radeon Pro 5500M:

      Chipset Model: AMD Radeon Pro 5500M
      VRAM (Total): 8 GB
      Displays:
        Color LCD:
          Resolution: 3072 x 1920 Retina

    Apple M1:

      Chipset Model: Apple M1
      Total Number of Cores: 8
`

	want := []GPUInfo{
		{Name: "Intel UHD Graphics 630", Vendor: "Intel", Memory: "1536 MB"},
		{Name: "AMD Radeon Pro 5500M", Vendor: "AMD", Memory: "8 GB"},
		{Name: "Apple M1", Vendor: "Apple"},
	}
	if got := parseSystemProfilerGPUs(output); !reflect.DeepEqual(got, want) {
		t.Errorf("parseSystemProfilerGPUs() = %+v, want %+v", got, want)
	}

	// A VRAM line before any chipset line belongs to no GPU.
	if got := parseSystemProfilerGPUs("VRAM (Total): 8 GB\n"); got != nil {
		t.Errorf("parseSystemProfilerGPUs(orphan VRAM) = %+v, want nil", got)
	}
}

func Test_ParseWmicGPUs(t *testing.T) {
	want := []GPUInfo{
		// 4293918720 is where the 32-bit AdapterRAM saturates: no figure.
		{Name: "NVIDIA GeForce GTX 1650", Vendor: "NVIDIA", Driver: "31.0.15.3623"},
		{Name: "Microsoft Basic Display Adapter", Vendor: "Microsoft"},
	}
	parseWmicGPUs := func(output string) []GPUInfo { return windowsGPUs(parseWmicVideoControllers(output), nil) }

	t.Run("real shape: leading blank line, columns sorted alphabetically", func(t *testing.T) {
		// `wmic ... get Name,AdapterRAM,DriverVersion /format:csv` ignores the
		// requested order and ends lines with CR CR LF.
		output := "\r\r\n" +
			"Node,AdapterRAM,DriverVersion,Name\r\r\n" +
			"WORKSTATION,4293918720,31.0.15.3623,NVIDIA GeForce GTX 1650\r\r\n" +
			"WORKSTATION,,,Microsoft Basic Display Adapter\r\r\n" +
			"WORKSTATION,1024,ignored,\r\r\n" +
			"too,short\r\r\n"
		if got := parseWmicGPUs(output); !reflect.DeepEqual(got, want) {
			t.Errorf("parseWmicGPUs() = %+v, want %+v", got, want)
		}
	})

	t.Run("columns in any other order are found by header name", func(t *testing.T) {
		output := "Node,Name,AdapterRAM,DriverVersion\r\n" +
			"WORKSTATION,NVIDIA GeForce GTX 1650,4293918720,31.0.15.3623\r\n" +
			"\r\n" +
			"WORKSTATION,Microsoft Basic Display Adapter,,\r\n"
		if got := parseWmicGPUs(output); !reflect.DeepEqual(got, want) {
			t.Errorf("parseWmicGPUs() = %+v, want %+v", got, want)
		}
	})

	t.Run("a comma in the last column stays in that column", func(t *testing.T) {
		output := "Node,AdapterRAM,DriverVersion,Name\r\n" +
			"WORKSTATION,1048576,1.0,Example Adapter, Rev. B\r\n"
		want := []GPUInfo{{Name: "Example Adapter, Rev. B", Vendor: statusUnknown, Memory: "1 MiB", Driver: "1.0"}}
		if got := parseWmicGPUs(output); !reflect.DeepEqual(got, want) {
			t.Errorf("parseWmicGPUs() = %+v, want %+v", got, want)
		}
	})

	t.Run("the header is never reported as a GPU", func(t *testing.T) {
		for _, output := range []string{
			"\r\r\nNode,AdapterRAM,DriverVersion,Name\r\r\n",
			"Node,AdapterRAM,DriverVersion\r\nWORKSTATION,1024,1.0\r\n",
			"No Instance(s) Available.\r\n",
			"",
		} {
			if got := parseWmicGPUs(output); got != nil {
				t.Errorf("parseWmicGPUs(%q) = %+v, want nil", output, got)
			}
		}
	})
}

func Test_ParsePowerShellGPUs(t *testing.T) {
	parsePowerShellGPUs := func(output string) []GPUInfo {
		return windowsGPUs(parsePowerShellVideoControllers(output), nil)
	}

	t.Run("one adapter is printed as an object", func(t *testing.T) {
		output := `{"Name":"NVIDIA GeForce GTX 1650","AdapterRAM":4293918720,"DriverVersion":"31.0.15.3623"}`
		want := []GPUInfo{{Name: "NVIDIA GeForce GTX 1650", Vendor: "NVIDIA", Driver: "31.0.15.3623"}}
		if got := parsePowerShellGPUs(output); !reflect.DeepEqual(got, want) {
			t.Errorf("parsePowerShellGPUs() = %+v, want %+v", got, want)
		}
	})

	t.Run("several adapters are printed as an array", func(t *testing.T) {
		output := "[\r\n" +
			`    {"Name":"Intel(R) UHD Graphics 630","AdapterRAM":1073741824,"DriverVersion":"31.0.101.2125"},` + "\r\n" +
			`    {"Name":"NVIDIA GeForce RTX 3080","AdapterRAM":4293918720,"DriverVersion":"32.0.15.6094"},` + "\r\n" +
			`    {"Name":"Microsoft Basic Display Adapter","AdapterRAM":null,"DriverVersion":null},` + "\r\n" +
			`    {"Name":"  ","AdapterRAM":1024,"DriverVersion":"ignored"}` + "\r\n" +
			"]\r\n"
		want := []GPUInfo{
			{Name: "Intel(R) UHD Graphics 630", Vendor: "Intel", Memory: "1024 MiB", Driver: "31.0.101.2125"},
			{Name: "NVIDIA GeForce RTX 3080", Vendor: "NVIDIA", Driver: "32.0.15.6094"},
			{Name: "Microsoft Basic Display Adapter", Vendor: "Microsoft"},
		}
		if got := parsePowerShellGPUs(output); !reflect.DeepEqual(got, want) {
			t.Errorf("parsePowerShellGPUs() = %+v, want %+v", got, want)
		}
	})

	t.Run("no adapters or unreadable output", func(t *testing.T) {
		for _, output := range []string{"", "\r\n", "Get-CimInstance : Access denied"} {
			if got := parsePowerShellGPUs(output); got != nil {
				t.Errorf("parsePowerShellGPUs(%q) = %+v, want nil", output, got)
			}
		}
	})
}

func Test_MergeGPUs(t *testing.T) {
	smi := []GPUInfo{{Name: "NVIDIA GeForce RTX 3080", Vendor: "NVIDIA", Memory: "10240 MiB"}}
	platform := []GPUInfo{
		{Name: "Intel UHD Graphics 630", Vendor: "Intel"},
		{Name: "NVIDIA Corporation GA102 [GeForce RTX 3080]", Vendor: "NVIDIA"},
		{Name: "Intel UHD Graphics 630", Vendor: "Intel"},
	}

	t.Run("nvidia-smi entries replace the platform's NVIDIA entries", func(t *testing.T) {
		want := []GPUInfo{smi[0], platform[0]}
		if got := mergeGPUs(smi, platform); !reflect.DeepEqual(got, want) {
			t.Errorf("mergeGPUs() = %+v, want %+v", got, want)
		}
	})

	t.Run("without nvidia-smi the platform's NVIDIA entries are kept", func(t *testing.T) {
		want := []GPUInfo{platform[0], platform[1]}
		if got := mergeGPUs(nil, platform); !reflect.DeepEqual(got, want) {
			t.Errorf("mergeGPUs() = %+v, want %+v", got, want)
		}
	})

	t.Run("nothing detected", func(t *testing.T) {
		if got := mergeGPUs(nil, nil); len(got) != 0 {
			t.Errorf("mergeGPUs(nil, nil) = %+v, want empty", got)
		}
	})
}

func Test_DetectVendor_EdgeCases(t *testing.T) {
	tests := map[string]string{
		"Quadro P2000":              "NVIDIA",
		"Tesla T4":                  "NVIDIA",
		"Advanced Micro Devices":    statusUnknown,
		"AMD FirePro":               "AMD",
		"Amdahl 470":                statusUnknown,
		"Microsoft Hyper-V Video":   "Microsoft",
		"Hyper-V virtual VGA":       "Microsoft",
		"Matrox G200 (Corporation)": statusUnknown,
		"":                          statusUnknown,
	}
	for name, want := range tests {
		if got := detectVendor(name); got != want {
			t.Errorf("detectVendor(%q) = %q, want %q", name, got, want)
		}
	}
}

func Test_FormatGPUInfo(t *testing.T) {
	t.Run("no GPUs", func(t *testing.T) {
		if got, want := formatGPUInfo(nil), "  Unavailable\n"; got != want {
			t.Errorf("formatGPUInfo(nil) = %q, want %q", got, want)
		}
	})

	t.Run("full and sparse GPUs", func(t *testing.T) {
		gpus := []GPUInfo{
			{
				Name: "Test GPU", Vendor: "NVIDIA", Memory: "8192 MiB", Driver: "1.0.0",
				ComputeCap: "8.6", ClockGraphics: "1500 MHz", ClockMemory: "7000 MHz",
			},
			{Name: "Generic Adapter", Vendor: statusUnknown},
		}
		want := "  Name:      Test GPU\n" +
			"  Vendor:    NVIDIA\n" +
			"  Memory:    8192 MiB\n" +
			"  Driver:    1.0.0\n" +
			"  Compute:   8.6\n" +
			"  Clock:     1500 MHz (graphics)\n" +
			"  Clock Mem: 7000 MHz (memory)\n" +
			"\n" +
			"  Name:      Generic Adapter\n"
		if got := formatGPUInfo(gpus); got != want {
			t.Errorf("formatGPUInfo() =\n%s\nwant\n%s", got, want)
		}
	})
}

func Test_WindowsGPUs_MemoryAtThe32BitCeiling(t *testing.T) {
	controllers := []windowsVideoController{
		{Name: "Intel(R) UHD Graphics 630", AdapterRAM: 1 << 30, DriverVersion: "31.0.101.2125"},
		{Name: "NVIDIA GeForce RTX 3080", AdapterRAM: 4293918720, DriverVersion: "32.0.15.6094"},
		{Name: "AMD Radeon RX 7900 XT", AdapterRAM: 4294967295},
		{Name: "NVIDIA GeForce GTX 1050", AdapterRAM: 2 << 30},
	}

	t.Run("without the registry the capped figure is omitted, never shown as 4095", func(t *testing.T) {
		got := windowsGPUs(controllers, nil)
		want := []GPUInfo{
			{Name: "Intel(R) UHD Graphics 630", Vendor: "Intel", Memory: "1024 MiB", Driver: "31.0.101.2125"},
			{Name: "NVIDIA GeForce RTX 3080", Vendor: "NVIDIA", Driver: "32.0.15.6094"},
			{Name: "AMD Radeon RX 7900 XT", Vendor: "AMD"},
			{Name: "NVIDIA GeForce GTX 1050", Vendor: "NVIDIA", Memory: "2048 MiB"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("windowsGPUs() = %+v, want %+v", got, want)
		}
	})

	t.Run("the 64-bit registry size replaces a capped figure only", func(t *testing.T) {
		registry := map[string]uint64{
			"nvidia geforce rtx 3080": 10 << 30,
			"amd radeon rx 7900 xt":   20 << 30,
			// Not at the ceiling: AdapterRAM is trusted as it is.
			"nvidia geforce gtx 1050": 3 << 30,
		}
		got := windowsGPUs(controllers, registry)
		want := []string{"1024 MiB", "10240 MiB", "20480 MiB", "2048 MiB"}
		for i, gpu := range got {
			if gpu.Memory != want[i] {
				t.Errorf("%s: memory = %q, want %q", gpu.Name, gpu.Memory, want[i])
			}
		}
	})

	if !anyAdapterRAMCapped(controllers) {
		t.Error("anyAdapterRAMCapped() = false for controllers at the ceiling")
	}
	if anyAdapterRAMCapped(controllers[:1]) {
		t.Error("anyAdapterRAMCapped() = true for a 1 GiB adapter")
	}
}

func Test_ParseRegistryGPUMemory(t *testing.T) {
	t.Run("one entry per display adapter class key", func(t *testing.T) {
		output := "[" +
			`{"DriverDesc":"Intel(R) UHD Graphics 630","MemorySize":1073741824},` +
			`{"DriverDesc":"NVIDIA GeForce RTX 3080 ","MemorySize":10737418240},` +
			// Some drivers store the size as REG_BINARY: eight little-endian bytes (here 8 GiB).
			`{"DriverDesc":"AMD Radeon RX 6600","MemorySize":[0,0,0,0,2,0,0,0]},` +
			// The basic display driver has no such value.
			`{"DriverDesc":"Microsoft Basic Display Adapter","MemorySize":null},` +
			`{"DriverDesc":null,"MemorySize":4096},` +
			`{"DriverDesc":"Odd Adapter","MemorySize":"not a number"}` +
			"]\r\n"
		want := map[string]uint64{
			"intel(r) uhd graphics 630": 1 << 30,
			"nvidia geforce rtx 3080":   10 << 30,
			"amd radeon rx 6600":        8 << 30,
		}
		if got := parseRegistryGPUMemory(output); !reflect.DeepEqual(got, want) {
			t.Errorf("parseRegistryGPUMemory() = %v, want %v", got, want)
		}
	})

	t.Run("a single adapter is printed as an object", func(t *testing.T) {
		got := parseRegistryGPUMemory(`{"DriverDesc":"NVIDIA GeForce RTX 4090","MemorySize":25757220864}`)
		if want := map[string]uint64{"nvidia geforce rtx 4090": 25757220864}; !reflect.DeepEqual(got, want) {
			t.Errorf("parseRegistryGPUMemory() = %v, want %v", got, want)
		}
	})

	t.Run("nothing usable", func(t *testing.T) {
		for _, output := range []string{
			"",
			"Get-ItemProperty : Requested registry access is not allowed.",
			`{"DriverDesc":"x","MemorySize":[1,2,3]}`,
		} {
			if got := parseRegistryGPUMemory(output); len(got) != 0 {
				t.Errorf("parseRegistryGPUMemory(%q) = %v, want empty", output, got)
			}
		}
	})
}
