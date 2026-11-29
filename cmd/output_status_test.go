package cmd

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/outputschema"
)

// listenerSummary renders a listener as "protocol address port process
// pid" for comparison, with "-" for a null.
func listenerSummary(listener output.Listener) string {
	process := "-"
	if listener.Process != nil {
		process = *listener.Process
	}
	return strings.Join([]string{
		listener.Protocol, listener.Address, numberOrDash(listener.Port), process, numberOrDash(listener.PID),
	}, " ")
}

func numberOrDash(number *int) string {
	if number == nil {
		return "-"
	}
	return strconv.Itoa(*number)
}

func listenerSummaries(data output.PortsData) []string {
	summaries := make([]string, 0, len(data.Listeners))
	for _, listener := range data.Listeners {
		summaries = append(summaries, listenerSummary(listener))
	}
	return summaries
}

// TestPortsDataFromEveryPlatformsTool feeds the samples the text tests use
// through the same parsers and checks the structured view of each socket.
func TestPortsDataFromEveryPlatformsTool(t *testing.T) {
	tests := []struct {
		name  string
		parse func(info *PortInfo)
		want  []string
	}{
		{
			name:  "linux ss",
			parse: func(info *PortInfo) { info.addSocketTable(sampleSS, ssLayout) },
			want: []string{
				"udp 127.0.0.53%lo 53 systemd-resolve 612",
				"udp 0.0.0.0 68 - -",
				"tcp 0.0.0.0 22 sshd 801",
				"tcp [::] 22 sshd 801",
			},
		},
		{
			name:  "linux netstat",
			parse: func(info *PortInfo) { info.addSocketTable(sampleLinuxNetstat, linuxNetstatLayout) },
			want: []string{
				"tcp 0.0.0.0 22 sshd 801",
				"tcp :: 22 sshd 801",
				"udp 127.0.0.53 53 systemd-resolve 612",
			},
		},
		{
			name: "macOS lsof",
			parse: func(info *PortInfo) {
				info.addLsofListeners(sampleLsofTCP, protoTCP)
				info.addLsofListeners(sampleLsofUDP, protoUDP)
			},
			want: []string{
				"tcp * 49152 rapportd 501",
				"tcp [::1] 3000 node 1234",
				"udp * 5353 mDNSRespo 300",
			},
		},
		{
			name:  "windows netstat",
			parse: func(info *PortInfo) { info.addWindowsNetstat(sampleWindowsNetstat) },
			want: []string{
				"tcp 0.0.0.0 135 - 1000",
				"tcp [::] 445 - 4",
				"udp 0.0.0.0 5353 - 2222",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := &PortInfo{Ports: []string{}}
			tt.parse(info)

			data := portsData(info)
			mustMatchSchema(t, outputschema.KindStatusPorts, &data)
			assertStrings(t, listenerSummaries(data), tt.want)

			if len(info.Listeners) != len(info.Ports) {
				t.Errorf("%d structured listeners for %d display lines", len(info.Listeners), len(info.Ports))
			}
			if data.TotalCount != data.TCPCount+data.UDPCount || data.TotalCount != len(data.Listeners) {
				t.Errorf("counts = %d tcp + %d udp = %d, listeners = %d", data.TCPCount, data.UDPCount, data.TotalCount, len(data.Listeners))
			}
		})
	}
}

func TestPortsDataEdgeCases(t *testing.T) {
	info := &PortInfo{
		UDPPorts: 1,
		Listeners: []portListener{
			{Proto: "UDP", Local: "*:*", PID: "not-a-pid"},
			{Proto: "sctp", Local: "0.0.0.0:9"},
			{Proto: "tcp", Local: "no-port", Owner: "-"},
			{Proto: "tcp", Local: "0.0.0.0:70000"},
		},
	}
	data := portsData(info)
	mustMatchSchema(t, outputschema.KindStatusPorts, &data)
	assertStrings(t, listenerSummaries(data), []string{
		"udp * - - -",
		"tcp no-port - - -",
		"tcp 0.0.0.0 - - -",
	})

	empty := portsData(&PortInfo{})
	document := mustMatchSchema(t, outputschema.KindStatusPorts, &empty)
	if !strings.Contains(document, `"listeners": []`) {
		t.Errorf("no listeners must be an empty array:\n%s", document)
	}
}

func TestMemorySizeBytes(t *testing.T) {
	tests := map[string]*int64{
		"8192 MiB": new(int64(8192 << 20)),
		"8 GB":     new(int64(8 << 30)),
		"1536 MB":  new(int64(1536 << 20)),
		"1.5 GiB":  new(int64(3 << 29)),
		"512 KB":   new(int64(512 << 10)),
		"":         nil,
		"[N/A]":    nil,
		"8":        nil,
		"lots MiB": nil,
		"8 parsec": nil,
		"-1 MiB":   nil,
	}
	for size, want := range tests {
		got := memorySizeBytes(size)
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("memorySizeBytes(%q) = %v, want %v", size, deref(got), deref(want))
		}
	}
}

func deref(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func TestStatusSectionsData(t *testing.T) {
	summary := systemSummary{
		User: "dev", Hostname: "dev-laptop", OS: "ubuntu 24.04", Platform: "ubuntu", PlatformVersion: "24.04",
		Shell: "/bin/bash", Terminal: statusUnknown, Memory: "32.0 GiB", MemoryBytes: 32 << 30,
	}
	hardware := hardwareInfo{Vendor: "Dell Inc.", Model: "XPS 13 9310"}
	cpu := CPUDetails{
		ModelName: "Example CPU 9000", Architecture: "amd64", BaseClock: "3.20 GHz",
		PhysicalCores: 8, LogicalCores: 16, ThreadsPerCore: 2, Sockets: 1, CoresPerSocket: 8,
		PCores: 4, ECores: 4, HasPECores: true,
	}
	gpus := parseNvidiaSmiGPUs("Example GPU 4000, 8192, 550.54, 8.9, 210, 405\nOther GPU, [N/A], 550.54, [N/A], [N/A], [N/A]\n")
	gpus = append(gpus, GPUInfo{Name: "Integrated Graphics", Vendor: statusUnknown})
	disks := []DiskInfo{{
		Device: "/dev/nvme0n1p2", Mountpoint: "/", Filesystem: "ext4",
		Total: 500 << 30, Used: 125 << 30, Free: 375 << 30, UsedPercent: 25,
	}}
	browsers := []BrowserInfo{{Name: "Firefox", Version: "133.0"}, {Name: "Chromium", Version: browserVersionInstalled}}

	data := output.StatusData{
		System:   systemData(summary, hardware),
		Memory:   memoryData(summary),
		CPU:      cpuData(cpu),
		GPUs:     gpusData(gpus),
		Disks:    disksData(disks),
		Browsers: browsersData(browsers),
		Projects: projectsData(projectsOverview{}, false, projectsQuery{}),
	}
	mustMatchSchema(t, outputschema.KindStatus, &data)

	if data.System.Terminal != nil || *data.System.Platform != "ubuntu" || *data.System.PlatformVersion != "24.04" {
		t.Errorf("system = %+v, want the platform split from its version and an unknown terminal as null", data.System)
	}
	if *data.Memory.TotalBytes != 32<<30 {
		t.Errorf("memory = %d bytes, want the exact byte count", *data.Memory.TotalBytes)
	}
	if *data.CPU.ClockGHz != 3.2 || *data.CPU.PerformanceCores != 4 || *data.CPU.EfficiencyCores != 4 {
		t.Errorf("cpu = %+v", data.CPU)
	}
	nvidia, unreported, integrated := data.GPUs[0], data.GPUs[1], data.GPUs[2]
	if *nvidia.MemoryBytes != 8192<<20 || *nvidia.GraphicsClockMHz != 210 || *nvidia.MemoryClockMHz != 405 ||
		*nvidia.ComputeCapability != "8.9" {
		t.Errorf("nvidia gpu = %+v", nvidia)
	}
	if unreported.MemoryBytes != nil || unreported.GraphicsClockMHz != nil {
		t.Errorf("gpu that reports [N/A] = %+v, want nulls", unreported)
	}
	if integrated.Vendor != nil || integrated.Driver != nil {
		t.Errorf("integrated gpu = %+v, want an unknown vendor as null", integrated)
	}
	if disk := data.Disks[0]; disk.TotalBytes != 500<<30 || disk.UsedPercent != 25 {
		t.Errorf("disk = %+v", disk)
	}
	if data.Browsers[1].Version != nil || *data.Browsers[0].Version != "133.0" {
		t.Errorf("browsers = %+v, want a null version for a browser that hides it", data.Browsers)
	}
}

func TestStatusDataOfAHostWithNothing(t *testing.T) {
	uniform := cpuData(CPUDetails{ModelName: statusUnknown, Architecture: "arm64", LogicalCores: 4, PCores: 0, HasPECores: true})
	if uniform.Model != nil || uniform.ClockGHz != nil || uniform.PerformanceCores != nil {
		t.Errorf("cpu = %+v, want nulls for what is unknown", uniform)
	}
	if memory := memoryData(systemSummary{Memory: statusUnknown}); memory.TotalBytes != nil {
		t.Errorf("memory = %+v, want null when unknown", memory)
	}

	data := output.StatusData{
		System:      systemData(systemSummary{Hostname: statusUnknown, OS: statusUnknown, Shell: statusUnknown}, hardwareInfo{}),
		CPU:         uniform,
		GPUs:        gpusData(nil),
		Disks:       disksData(nil),
		Browsers:    browsersData(nil),
		Runtimes:    runtimesData(nil, nil),
		Databases:   databasesData(nil, nil, nil, false),
		Network:     networkData(&NetworkDetails{}),
		Ports:       portsData(&PortInfo{}),
		AIAgents:    aiAgentsData(aiAgentNames, nil, nil),
		Packages:    packagesData(nil, false),
		CloudNative: cloudNativeData(cloudCLINames(), nil),
		Projects:    projectsData(projectsOverview{}, false, projectsQuery{}),
	}
	document := mustMatchSchema(t, outputschema.KindStatus, &data)
	if strings.Contains(document, statusUnknown) {
		t.Errorf("the text placeholder %q reached the JSON output:\n%s", statusUnknown, document)
	}
}

func TestSchemaOutput(t *testing.T) {
	list, err := schemaOutput(nil, false)
	if err != nil {
		t.Fatalf("listing the kinds: %v", err)
	}
	listed := strings.Split(strings.TrimSuffix(string(list), "\n"), "\n")
	if !slices.Equal(listed, kindNames()) || len(listed) != len(outputschema.Kinds()) {
		t.Errorf("listed kinds = %v, want one per line: %v", listed, kindNames())
	}

	for _, name := range []string{"StatusPorts", "statusports"} {
		schema, schemaErr := schemaOutput([]string{name}, false)
		if schemaErr != nil {
			t.Fatalf("schema %s: %v", name, schemaErr)
		}
		if !strings.Contains(string(schema), `"$id": "`+outputschema.KindStatusPorts.ID()+`"`) {
			t.Errorf("schema %s is not the StatusPorts schema:\n%.200s", name, schema)
		}
	}

	bundle, err := schemaOutput(nil, true)
	if err != nil {
		t.Fatalf("schema --all: %v", err)
	}
	for _, kind := range outputschema.Kinds() {
		if !strings.Contains(string(bundle), `"$id": "`+kind.ID()+`"`) {
			t.Errorf("the bundle does not contain the %s schema", kind)
		}
	}

	envelope, err := schemaOutput([]string{"Envelope"}, false)
	if err != nil || !strings.Contains(string(envelope), `"$id": "`+outputschema.BaseURL+outputschema.EnvelopeFile+`"`) {
		t.Errorf("schema envelope: err = %v, want the shared definitions:\n%.200s", err, envelope)
	}

	if _, unknownErr := schemaOutput([]string{"Nope"}, false); !isUsageError(unknownErr) ||
		!strings.Contains(unknownErr.Error(), "StatusPorts") {
		t.Errorf("schema of an unknown kind: err = %v, want a usage error listing the kinds", unknownErr)
	}
	if _, err := schemaOutput([]string{"Status"}, true); !isUsageError(err) {
		t.Errorf("--all with a kind: err = %v, want a usage error", err)
	}
}

func TestPendingDetailViewRejectsJSON(t *testing.T) {
	t.Cleanup(func() { outputFlag = outputText })

	outputFlag = outputJSON
	for _, cmd := range []string{"gcp", "azure", "kubernetes"} {
		sub, _, err := CloudNativeCmd.Find([]string{cmd})
		if err != nil {
			t.Fatal(err)
		}
		runErr := sub.RunE(sub, nil)
		if !isUsageError(runErr) || !strings.Contains(runErr.Error(), "has no json output") {
			t.Errorf("%s --output json: err = %v, want a usage error", cmd, runErr)
		}
	}

	outputFlag = outputText
	printed := captureOutput(func() {
		if err := CloudNativeGCPCmd.RunE(CloudNativeGCPCmd, nil); err != nil {
			t.Errorf("text output failed: %v", err)
		}
	})
	assertText(t, printed, "GCP detailed view: implementation todo\n")
}

func TestListingFailedError(t *testing.T) {
	err := listingFailedError(mgrNpm, errorRunningPrefix+" npm list: exit status 1\nstack trace")
	if err == nil || isUsageError(err) || errors.Is(err, errInterrupted) {
		t.Fatalf("err = %v, want an ordinary failure", err)
	}
	if got, want := err.Error(), "listing npm packages: "+errorRunningPrefix+" npm list: exit status 1"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}
