package output_test

import (
	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/outputschema"
)

// Every value in the fixtures is made up: the repo is public, so no real
// host names, users, addresses or account IDs belong here.

// fixture is one representative document of a kind.
type fixture struct {
	kind outputschema.Kind
	// name tells the fixtures of a kind apart: "full" has every field
	// populated, "empty" is what a host with nothing installed reports.
	name string
	data any
}

func fixtures() []fixture {
	return []fixture{
		{outputschema.KindVersion, "full", &output.VersionData{Version: "1.2.3", Commit: "abc1234"}},
		{outputschema.KindVersion, "empty", &output.VersionData{Version: "dev", Commit: "unknown"}},
		{outputschema.KindStatusRuntimes, "full", new(fullRuntimes())},
		{outputschema.KindStatusRuntimes, "empty", new(emptyRuntimes())},
		{outputschema.KindStatusPackages, "full", new(fullPackages())},
		{outputschema.KindStatusPackages, "empty", new(emptyPackages())},
		{outputschema.KindStatusProjects, "full", new(fullProjects())},
		{outputschema.KindStatusProjects, "empty", new(emptyProjects())},
		{outputschema.KindStatusDatabases, "full", new(fullDatabases())},
		{outputschema.KindStatusDatabases, "empty", new(emptyDatabases())},
		{outputschema.KindStatusNetwork, "full", new(fullNetwork())},
		{outputschema.KindStatusNetwork, "empty", &output.NetworkData{}},
		{outputschema.KindStatusContainers, "full", new(fullContainers())},
		{outputschema.KindStatusContainers, "empty", new(emptyContainers())},
		{outputschema.KindStatusSecurity, "full", new(fullSecurity())},
		{outputschema.KindStatusSecurity, "empty", new(emptySecurity())},
		{outputschema.KindStatusSystemctl, "full", &output.SystemctlData{
			Available: true,
			System:    output.ServiceCounts{Running: 42, Failed: 1},
			User:      output.ServiceCounts{Running: 7},
		}},
		{outputschema.KindStatusSystemctl, "empty", &output.SystemctlData{UnavailableReason: new(output.SystemdNotInstalled)}},
		{outputschema.KindStatusGit, "full", &output.GitData{
			Installed:  true,
			UserName:   new("Dev Example"),
			UserEmail:  new("dev@example.test"),
			CoreEditor: new("vim"),
		}},
		{outputschema.KindStatusGit, "empty", &output.GitData{}},
		{outputschema.KindStatusPorts, "full", new(fullPorts())},
		{outputschema.KindStatusPorts, "empty", &output.PortsData{}},
		{outputschema.KindStatusCloudNative, "full", new(fullCloudNative())},
		{outputschema.KindStatusCloudNative, "empty", new(emptyCloudNative())},
		{outputschema.KindStatusCloudNativeAWS, "full", new(fullAWS())},
		{outputschema.KindStatusCloudNativeAWS, "empty", &output.CloudNativeAWSData{}},
		{outputschema.KindBootstrapStatus, "full", new(fullBootstrap())},
		{outputschema.KindBootstrapStatus, "empty", &output.BootstrapStatusData{Configured: true, OperatingSystem: "linux"}},
		{outputschema.KindStatus, "full", new(fullStatus())},
		{outputschema.KindStatus, "empty", new(emptyStatus())},
	}
}

func fullRuntimes() output.RuntimesData {
	return output.RuntimesData{Runtimes: []output.Runtime{
		{
			Tool: output.Tool{
				Name: "Python", Installed: true, Version: new("3.12.3"),
				Update: &output.Update{Version: "3.13.1"},
			},
			Category: output.CategoryLanguage,
		},
		{
			Tool: output.Tool{
				Name: "Node.js", Installed: true, Version: new("20.11.0"),
				Update: &output.Update{Version: "22.12.0", LTS: true},
			},
			Category: output.CategoryLanguage,
		},
		{Tool: output.Tool{Name: "Go", Installed: true, Version: new("1.25.5")}, Category: output.CategoryLanguage},
		{Tool: output.Tool{Name: "Ruby"}, Category: output.CategoryLanguage},
		{Tool: output.Tool{Name: "pyenv", Installed: true, Version: new("2.4.0")}, Category: output.CategoryVersionManager},
		{Tool: output.Tool{Name: "Steam", Installed: true}, Category: output.CategoryGaming},
	}}
}

func emptyRuntimes() output.RuntimesData {
	return output.RuntimesData{Runtimes: []output.Runtime{
		{Tool: output.Tool{Name: "Python"}, Category: output.CategoryLanguage},
		{Tool: output.Tool{Name: "nvm"}, Category: output.CategoryVersionManager},
	}}
}

func fullPackages() output.PackagesData {
	return output.PackagesData{Managers: []output.PackageSource{
		{
			Name: "apt", Installed: true, Unit: "packages", PackageCount: 212, UpdatesAvailable: 3,
			QueryCommand: "apt-mark showmanual", Listing: []string{"curl", "git"},
		},
		{Name: "npm", Installed: true, Unit: "packages", PackageCount: 4, QueryCommand: "npm list -g --depth=0"},
		{Name: "ollama", Installed: true, Unit: "models", PackageCount: 2, QueryCommand: "ollama list"},
		{Name: "vagrant", Unit: "VMs", QueryCommand: "vagrant box list"},
	}}
}

func emptyPackages() output.PackagesData {
	return output.PackagesData{Managers: []output.PackageSource{
		{Name: "apt", Unit: "packages", QueryCommand: "apt-mark showmanual"},
	}}
}

func fullProjects() output.ProjectsData {
	return output.ProjectsData{
		Directory:       "~/src",
		DirectoryExists: true,
		Filter:          output.FilterAll,
		TotalCount:      2,
		DirtyCount:      1,
		Repositories: []output.Repository{
			{
				Path:             "/home/dev/src/example-app",
				Remote:           new("example-org/example-app"),
				ModifiedAt:       "2026-01-01T10:00:00Z",
				Dirty:            true,
				DirtyReasons:     []string{output.DirtyUncommittedChanges, output.DirtyUnpushedCommits, output.DirtyCIFailed},
				UncommittedFiles: 2,
				UntrackedFiles:   1,
				UnpushedCommits:  3,
				CIStatus:         "failure",
				CIChecks: []output.CICheck{
					{Name: "build", Conclusion: new("success")},
					{Name: "test", Conclusion: new("failure")},
					{Name: "deploy"},
				},
				Languages: []output.Language{
					{Name: "Go", SizeBytes: 90000, Percent: 90},
					{Name: "Shell", SizeBytes: 10000, Percent: 10},
				},
				StatusLines: []string{"modified:   main.go", "notes.txt"},
			},
			{
				Path:       "/home/dev/src/scratch",
				ModifiedAt: "2025-12-24T08:30:00Z",
				CIStatus:   output.CINone,
			},
		},
	}
}

func emptyProjects() output.ProjectsData {
	return output.ProjectsData{Directory: "~/src", Filter: output.FilterAll}
}

func fullDatabases() output.DatabasesData {
	return output.DatabasesData{Databases: []output.Database{
		{
			Name: "postgres", Installed: true, Running: true, Version: new("16.6"),
			Update: &output.Update{Version: "17.2"},
			Client: output.DatabaseClient{Binary: "psql", Path: new("/usr/bin/psql")},
			Server: &output.DatabaseServer{Binary: "postgres", Path: new("/usr/lib/postgresql/16/bin/postgres"), Version: new("16.6")},
			Environment: []output.EnvVar{
				{Name: "PGHOST", Value: "db.example.test"},
				{Name: "PGPASSWORD", Value: "********", Redacted: true},
			},
		},
		{
			Name: "sqlite3", Installed: true, Version: new("3.45.1"),
			Client:    output.DatabaseClient{Binary: "sqlite3", Path: new("/usr/bin/sqlite3")},
			FileCount: 1,
			Files:     []string{"/home/dev/src/example-app/dev.sqlite3"},
		},
		{
			Name:   "redis",
			Client: output.DatabaseClient{Binary: "redis-cli"},
			Server: &output.DatabaseServer{Binary: "redis-server"},
		},
	}}
}

func emptyDatabases() output.DatabasesData {
	return output.DatabasesData{Databases: []output.Database{
		{Name: "sqlite3", Client: output.DatabaseClient{Binary: "sqlite3"}},
	}}
}

func fullNetwork() output.NetworkData {
	return output.NetworkData{
		InternetReachable: true,
		PublicIP:          new("203.0.113.7"),
		DefaultGateway:    new("192.0.2.1"),
		PrimaryInterface:  new("wlan0"),
		VPN:               output.VPN{Active: true, Interface: new("wg0"), Gateway: new("198.51.100.1")},
		WiFi: &output.WiFi{
			SSID:         "example-wifi",
			FrequencyGHz: new(5.18),
			Standard:     new("802.11ac/ax"),
			SignalDBm:    new(-52),
			Quality:      new("good"),
			SpeedMbps:    new(866.7),
		},
		DNS: output.DNS{System: []string{"192.0.2.53"}, VPN: []string{"198.51.100.53"}},
		Interfaces: []output.Interface{
			{Name: "lo", IPv4: new("127.0.0.1"), Up: true, Loopback: true},
			{Name: "wlan0", IPv4: new("192.0.2.10"), Up: true, Primary: true},
			{Name: "wg0", IPv4: new("198.51.100.2"), Up: true, VPN: true},
			{Name: "eth0"},
		},
	}
}

func fullContainers() output.ContainersData {
	return output.ContainersData{
		Runtimes: []output.ContainerRuntime{
			{
				Name: "docker", Installed: true, RunningContainers: 2, ImageCount: 2,
				Images: []string{"example/app:latest", "postgres:16"},
			},
			{Name: "podman"},
		},
		Virtualization: output.Virtualization{Virtualized: true, Type: new("kvm")},
	}
}

func emptyContainers() output.ContainersData {
	return output.ContainersData{Runtimes: []output.ContainerRuntime{{Name: "docker"}, {Name: "podman"}}}
}

// emptySecurity is a machine with none of the tools, plus a gpg that was
// stopped for not answering.
func emptySecurity() output.SecurityData {
	return output.SecurityData{
		SSHAgent: output.SSHAgent{Status: output.ProbeNotInstalled},
		GPG:      output.GPG{Installed: true, Status: output.ProbeTimedOut},
		Keyring:  output.Keyring{Status: output.ProbeUnsupported},
	}
}

func fullSecurity() output.SecurityData {
	return output.SecurityData{
		SSHAgent: output.SSHAgent{Installed: true, Status: output.ProbeOK, Keys: []output.SSHKey{
			{Bits: new(256), Fingerprint: "SHA256:EXAMPLEexample...", Comment: "dev@dev-laptop", Type: new("ED25519")},
			{Fingerprint: "SHA256:OTHERexample0...", Comment: "/home/dev/.ssh/id_example"},
		}},
		GPG: output.GPG{Installed: true, Status: output.ProbeOK, Keys: []output.GPGKey{
			{Algorithm: new("rsa4096"), KeyID: "0A1B2C3D", UserID: "Dev Example <dev@example.test>"},
			{KeyID: "4E5F6A7B", UserID: "Other Example <other@example.test>"},
		}},
		Keyring: output.Keyring{Supported: true, Status: output.ProbeOK, KeyCount: 3},
	}
}

func fullPorts() output.PortsData {
	return output.PortsData{
		TCPCount:   2,
		UDPCount:   2,
		TotalCount: 4,
		Listeners: []output.Listener{
			{Protocol: output.ProtocolTCP, Address: "0.0.0.0", Port: new(22), Process: new("sshd"), PID: new(812)},
			{Protocol: output.ProtocolTCP, Address: "[::1]", Port: new(5432)},
			{Protocol: output.ProtocolUDP, Address: "*", Port: new(5353), Process: new("avahi-daemon"), PID: new(640)},
			{Protocol: output.ProtocolUDP, Address: "*"},
		},
	}
}

func fullCloudNative() output.CloudNativeData {
	return output.CloudNativeData{CLIs: []output.CloudCLI{
		{Name: "aws", Installed: true, Configured: true, Version: new("2.33.1"), ProfileCount: 2, Connected: true},
		{Name: "gcloud", Installed: true},
		{Name: "az"},
		{
			Name: "kubectl", Installed: true, Configured: true, Version: new("1.31.0"),
			KustomizeVersion: new("5.4.2"), ProfileCount: 1,
		},
	}}
}

func emptyCloudNative() output.CloudNativeData {
	return output.CloudNativeData{CLIs: []output.CloudCLI{{Name: "aws"}, {Name: "gcloud"}, {Name: "az"}, {Name: "kubectl"}}}
}

func fullAWS() output.CloudNativeAWSData {
	return output.CloudNativeAWSData{
		Installed: true,
		Version:   new("2.33.1"),
		Profiles: []output.AWSProfile{
			{
				Name: "default", Default: true, Connected: true, DefaultRegion: new("us-east-1"),
				Regions: []output.AWSRegion{{
					Name: "us-east-1", Default: true, ResourceCount: 5,
					Resources: []output.AWSResource{{Type: "ec2::instance", Count: 2}, {Type: "s3::bucket", Count: 3}},
				}},
			},
			{Name: "sandbox-********", Connected: true, Error: new("failed to get shared config profile, sandbox-********")},
			{Name: "expired"},
		},
	}
}

func fullBootstrap() output.BootstrapStatusData {
	return output.BootstrapStatusData{
		OperatingSystem: "linux",
		Sections: []output.BootstrapSection{
			{Name: "Directories", Configured: true, Report: []string{"PRESENT ~/src", "PRESENT ~/bin"}},
			{
				Name:   "Tools",
				Report: []string{"INSTALLED git", "MISSING tmux"},
				NotInPlace: []output.BootstrapStep{
					{Step: "tmux", Reason: "command not found"},
				},
			},
		},
	}
}

func fullStatus() output.StatusData {
	return output.StatusData{
		System: output.SystemInfo{
			User:            new("dev"),
			Hostname:        new("dev-laptop"),
			Platform:        new("ubuntu"),
			PlatformVersion: new("24.04"),
			Shell:           new("/bin/bash"),
			Terminal:        new("xterm-256color"),
			Hardware:        new("LENOVO ThinkPad X1 Carbon Gen 9 (20XW00FPUS)"),
			HardwareVendor:  new("LENOVO"),
			HardwareModel:   new("ThinkPad X1 Carbon Gen 9"),
			HardwareModelID: new("20XW00FPUS"),
		},
		CPU: output.CPU{
			Model: new("Example CPU 9000"), Architecture: "amd64", ClockGHz: new(3.2),
			PhysicalCores: 8, LogicalCores: 16, ThreadsPerCore: 2, Sockets: 1, CoresPerSocket: 8,
			PerformanceCores: new(4), EfficiencyCores: new(4),
		},
		GPUs: []output.GPU{
			{
				Name: "Example GPU 4000", Vendor: new("NVIDIA"), MemoryBytes: new(int64(8589934592)),
				Driver: new("550.54"), ComputeCapability: new("8.9"), GraphicsClockMHz: new(210), MemoryClockMHz: new(405),
			},
			{Name: "Integrated Graphics"},
		},
		Memory: output.Memory{TotalBytes: new(uint64(34359738368))},
		Disks: []output.Disk{{
			Device: "/dev/nvme0n1p2", Mountpoint: "/", Filesystem: "ext4",
			TotalBytes: 500107862016, UsedBytes: 125026965504, FreeBytes: 375080896512, UsedPercent: 25.5,
		}},
		Runtimes:  fullRuntimes(),
		Databases: fullDatabases(),
		Network:   fullNetwork(),
		Ports:     fullPorts(),
		Browsers:  []output.Browser{{Name: "Firefox", Version: new("133.0")}, {Name: "Chromium"}},
		AIAgents: []output.Tool{
			{Name: "claude", Installed: true, Version: new("2.0.1"), Update: &output.Update{Version: "2.1.0"}},
			{Name: "aider"},
		},
		PackageManagers: []output.PackageManager{
			{Tool: output.Tool{Name: "apt", Installed: true, Version: new("2.7.14")}, Category: output.ManagerSystem},
			{Tool: output.Tool{Name: "pyenv"}, Category: output.ManagerLanguage},
			{
				Tool:     output.Tool{Name: "npm", Installed: true, Version: new("10.2.4"), Update: &output.Update{Version: "11.0.0"}},
				Category: output.ManagerRuntime,
			},
			{Tool: output.Tool{Name: "vagrant"}, Category: output.ManagerInfrastructure},
		},
		Packages:    fullPackages(),
		CloudNative: fullCloudNative(),
		Projects:    fullProjects(),
	}
}

func emptyStatus() output.StatusData {
	return output.StatusData{
		CPU:         output.CPU{Architecture: "arm64", LogicalCores: 1, ThreadsPerCore: 1, Sockets: 1, CoresPerSocket: 1},
		Runtimes:    emptyRuntimes(),
		Databases:   emptyDatabases(),
		Packages:    emptyPackages(),
		CloudNative: emptyCloudNative(),
		Projects:    emptyProjects(),
	}
}
