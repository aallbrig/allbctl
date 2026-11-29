package output

// StatusData is the data of a Status document: the full system report. The
// Runtimes, Databases, Network, Ports, Packages, CloudNative and Projects
// sections are the data of the corresponding subcommand's document.
type StatusData struct {
	System          SystemInfo       `json:"system"`
	CPU             CPU              `json:"cpu"`
	GPUs            []GPU            `json:"gpus"`
	Memory          Memory           `json:"memory"`
	Disks           []Disk           `json:"disks"`
	Runtimes        RuntimesData     `json:"runtimes"`
	Databases       DatabasesData    `json:"databases"`
	Network         NetworkData      `json:"network"`
	Ports           PortsData        `json:"ports"`
	Browsers        []Browser        `json:"browsers"`
	AIAgents        []Tool           `json:"aiAgents"`
	PackageManagers []PackageManager `json:"packageManagers"`
	Packages        PackagesData     `json:"packages"`
	CloudNative     CloudNativeData  `json:"cloudNative"`
	Projects        ProjectsData     `json:"projects"`
}

// SystemInfo identifies the machine and the session.
type SystemInfo struct {
	User            *string `json:"user"`
	Hostname        *string `json:"hostname"`
	Platform        *string `json:"platform"`
	PlatformVersion *string `json:"platformVersion"`
	Shell           *string `json:"shell"`
	Terminal        *string `json:"terminal"`
	// Hardware is the one-line description; the fields after it are its parts.
	Hardware        *string `json:"hardware"`
	HardwareVendor  *string `json:"hardwareVendor"`
	HardwareModel   *string `json:"hardwareModel"`
	HardwareModelID *string `json:"hardwareModelId"`
}

// CPU describes the processor.
type CPU struct {
	Model            *string  `json:"model"`
	Architecture     string   `json:"architecture"`
	ClockGHz         *float64 `json:"clockGHz"`
	PhysicalCores    int      `json:"physicalCores"`
	LogicalCores     int      `json:"logicalCores"`
	ThreadsPerCore   int      `json:"threadsPerCore"`
	Sockets          int      `json:"sockets"`
	CoresPerSocket   int      `json:"coresPerSocket"`
	PerformanceCores *int     `json:"performanceCores"`
	EfficiencyCores  *int     `json:"efficiencyCores"`
}

// GPU describes one graphics adapter.
type GPU struct {
	Name              string  `json:"name"`
	Vendor            *string `json:"vendor"`
	MemoryBytes       *int64  `json:"memoryBytes"`
	Driver            *string `json:"driver"`
	ComputeCapability *string `json:"computeCapability"`
	GraphicsClockMHz  *int    `json:"graphicsClockMHz"`
	MemoryClockMHz    *int    `json:"memoryClockMHz"`
}

// Memory describes main memory.
type Memory struct {
	TotalBytes *uint64 `json:"totalBytes"`
}

// Disk describes one disk holding user data.
type Disk struct {
	Device      string  `json:"device"`
	Mountpoint  string  `json:"mountpoint"`
	Filesystem  string  `json:"filesystem"`
	TotalBytes  uint64  `json:"totalBytes"`
	UsedBytes   uint64  `json:"usedBytes"`
	FreeBytes   uint64  `json:"freeBytes"`
	UsedPercent float64 `json:"usedPercent"`
}

// Browser is a web browser that was found.
type Browser struct {
	Name    string  `json:"name"`
	Version *string `json:"version"`
}

// Package manager categories.
const (
	ManagerSystem         = "system"
	ManagerLanguage       = "language"
	ManagerRuntime        = "runtime"
	ManagerInfrastructure = "infrastructure"
)

// PackageManager is a package or version manager allbctl looks for.
type PackageManager struct {
	Tool
	Category string `json:"category"`
}
