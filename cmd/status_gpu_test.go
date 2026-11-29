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
	output := "Node,AdapterRAM,Name,DriverVersion\r\n" +
		"\r\n" +
		"WORKSTATION,4293918720,NVIDIA GeForce GTX 1650,31.0.15.3623\r\n" +
		"WORKSTATION,,Microsoft Basic Display Adapter,\r\n" +
		"WORKSTATION,1024,Name,ignored\r\n" +
		"WORKSTATION,1024,,ignored\r\n" +
		"too,short\r\n"

	want := []GPUInfo{
		{Name: "NVIDIA GeForce GTX 1650", Vendor: "NVIDIA", Memory: "4095 MB", Driver: "31.0.15.3623"},
		{Name: "Microsoft Basic Display Adapter", Vendor: "Microsoft"},
	}
	if got := parseWmicGPUs(output); !reflect.DeepEqual(got, want) {
		t.Errorf("parseWmicGPUs() = %+v, want %+v", got, want)
	}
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
