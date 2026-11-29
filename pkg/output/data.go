package output

// VersionData is the data of a Version document.
type VersionData struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

// Runtime categories.
const (
	CategoryLanguage       = "language"
	CategoryVersionManager = "version-manager"
	CategoryGaming         = "gaming"
)

// RuntimesData is the data of a StatusRuntimes document.
type RuntimesData struct {
	Runtimes []Runtime `json:"runtimes"`
}

// Runtime is a language runtime or version manager allbctl probes for.
type Runtime struct {
	Tool
	Category string `json:"category"`
}

// PackagesData is the data of a StatusPackages document.
type PackagesData struct {
	Managers []PackageSource `json:"managers"`
}

// PackageSource is a package manager and what it has installed.
type PackageSource struct {
	Name             string   `json:"name"`
	Installed        bool     `json:"installed"`
	Unit             string   `json:"unit"`
	PackageCount     int      `json:"packageCount"`
	UpdatesAvailable int      `json:"updatesAvailable"`
	QueryCommand     string   `json:"queryCommand"`
	Listing          []string `json:"listing"`
}

// Repository filters of a StatusProjects document.
const (
	FilterAll   = "all"
	FilterDirty = "dirty"
	FilterClean = "clean"
)

// Reasons a repository is dirty.
const (
	DirtyUncommittedChanges = "uncommitted-changes"
	DirtyUnpushedCommits    = "unpushed-commits"
	DirtyNoUpstream         = "no-upstream"
	DirtyCIFailed           = "ci-failed"
	DirtyCIPending          = "ci-pending"
)

// CINone is the ciStatus of a repository without (reachable) CI; the other
// states are success, failure and pending.
const CINone = "none"

// ProjectsData is the data of a StatusProjects document.
type ProjectsData struct {
	Directory       string       `json:"directory"`
	DirectoryExists bool         `json:"directoryExists"`
	Filter          string       `json:"filter"`
	TotalCount      int          `json:"totalCount"`
	DirtyCount      int          `json:"dirtyCount"`
	Repositories    []Repository `json:"repositories"`
}

// Repository is one git repository.
type Repository struct {
	Path             string     `json:"path"`
	Remote           *string    `json:"remote"`
	ModifiedAt       string     `json:"modifiedAt"`
	Dirty            bool       `json:"dirty"`
	DirtyReasons     []string   `json:"dirtyReasons"`
	UncommittedFiles int        `json:"uncommittedFiles"`
	UntrackedFiles   int        `json:"untrackedFiles"`
	UnpushedCommits  int        `json:"unpushedCommits"`
	CIStatus         string     `json:"ciStatus"`
	CIChecks         []CICheck  `json:"ciChecks"`
	Languages        []Language `json:"languages"`
	StatusLines      []string   `json:"statusLines"`
}

// CICheck is one CI check run of a repository's current commit.
type CICheck struct {
	Name       string  `json:"name"`
	Conclusion *string `json:"conclusion"`
}

// Language is one language's share of a repository.
type Language struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	Percent   int    `json:"percent"`
}

// DatabasesData is the data of a StatusDatabases document.
type DatabasesData struct {
	Databases []Database `json:"databases"`
}

// Database is one database system allbctl knows how to detect.
type Database struct {
	Name        string          `json:"name"`
	Installed   bool            `json:"installed"`
	Running     bool            `json:"running"`
	Version     *string         `json:"version"`
	Update      *Update         `json:"update"`
	Client      DatabaseClient  `json:"client"`
	Server      *DatabaseServer `json:"server"`
	FileCount   int             `json:"fileCount"`
	Files       []string        `json:"files"`
	Environment []EnvVar        `json:"environment"`
}

// DatabaseClient is a database's client program.
type DatabaseClient struct {
	Binary string  `json:"binary"`
	Path   *string `json:"path"`
}

// DatabaseServer is a database's server program.
type DatabaseServer struct {
	Binary  string  `json:"binary"`
	Path    *string `json:"path"`
	Version *string `json:"version"`
}

// EnvVar is an environment variable whose value has been through
// pkg/redact.
type EnvVar struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Redacted bool   `json:"redacted"`
}

// NetworkData is the data of a StatusNetwork document.
type NetworkData struct {
	InternetReachable bool        `json:"internetReachable"`
	PublicIP          *string     `json:"publicIp"`
	DefaultGateway    *string     `json:"defaultGateway"`
	PrimaryInterface  *string     `json:"primaryInterface"`
	VPN               VPN         `json:"vpn"`
	WiFi              *WiFi       `json:"wifi"`
	DNS               DNS         `json:"dns"`
	Interfaces        []Interface `json:"interfaces"`
}

// VPN is the state of the VPN tunnel.
type VPN struct {
	Active    bool    `json:"active"`
	Interface *string `json:"interface"`
	Gateway   *string `json:"gateway"`
}

// WiFi describes the wireless network of the primary interface.
type WiFi struct {
	SSID         string   `json:"ssid"`
	FrequencyGHz *float64 `json:"frequencyGHz"`
	Standard     *string  `json:"standard"`
	SignalDBm    *int     `json:"signalDbm"`
	Quality      *string  `json:"quality"`
	SpeedMbps    *float64 `json:"speedMbps"`
}

// DNS lists the configured DNS servers.
type DNS struct {
	System []string `json:"system"`
	VPN    []string `json:"vpn"`
}

// Interface is one network interface.
type Interface struct {
	Name     string  `json:"name"`
	IPv4     *string `json:"ipv4"`
	Up       bool    `json:"up"`
	Loopback bool    `json:"loopback"`
	VPN      bool    `json:"vpn"`
	Primary  bool    `json:"primary"`
}

// ContainersData is the data of a StatusContainers document.
type ContainersData struct {
	Runtimes       []ContainerRuntime `json:"runtimes"`
	Virtualization Virtualization     `json:"virtualization"`
}

// ContainerRuntime is one container CLI and what it manages.
type ContainerRuntime struct {
	Name              string   `json:"name"`
	Installed         bool     `json:"installed"`
	RunningContainers int      `json:"runningContainers"`
	ImageCount        int      `json:"imageCount"`
	Images            []string `json:"images"`
}

// Virtualization says whether the host is itself a guest.
type Virtualization struct {
	Virtualized bool    `json:"virtualized"`
	Type        *string `json:"type"`
}

// SecurityData is the data of a StatusSecurity document. It only ever
// holds public identifiers of keys.
type SecurityData struct {
	SSHAgent SSHAgent `json:"sshAgent"`
	GPG      GPG      `json:"gpg"`
	Keyring  Keyring  `json:"keyring"`
}

// How asking one of the key-inventory tools went. Only ProbeOK makes the
// keys (or key count) next to it a complete answer.
const (
	// ProbeOK: the tool answered.
	ProbeOK = "ok"
	// ProbeNotInstalled: the tool is not on this machine.
	ProbeNotInstalled = "notInstalled"
	// ProbeNotConfigured: the tool has nothing to ask (no reachable SSH
	// agent, no GnuPG keyring), so it was not run.
	ProbeNotConfigured = "notConfigured"
	// ProbeTimedOut: the tool was stopped for not answering in time.
	ProbeTimedOut = "timedOut"
	// ProbeError: the tool ran and failed.
	ProbeError = "error"
	// ProbeUnsupported: this operating system has no such thing.
	ProbeUnsupported = "unsupported"
)

// SSHAgent lists the identities loaded in the SSH agent.
type SSHAgent struct {
	Installed bool `json:"installed"`
	// Status is one of the Probe… constants.
	Status string   `json:"status"`
	Keys   []SSHKey `json:"keys"`
}

// SSHKey is one identity of the SSH agent.
type SSHKey struct {
	Bits        *int    `json:"bits"`
	Fingerprint string  `json:"fingerprint"`
	Comment     string  `json:"comment"`
	Type        *string `json:"type"`
}

// GPG lists the GPG public keys.
type GPG struct {
	Installed bool `json:"installed"`
	// Status is one of the Probe… constants.
	Status string   `json:"status"`
	Keys   []GPGKey `json:"keys"`
}

// GPGKey is one GPG public key.
type GPGKey struct {
	Algorithm *string `json:"algorithm"`
	KeyID     string  `json:"keyId"`
	UserID    string  `json:"userId"`
}

// Keyring summarizes the Linux kernel user keyring.
type Keyring struct {
	Supported bool `json:"supported"`
	// Status is one of the Probe… constants.
	Status   string `json:"status"`
	KeyCount int    `json:"keyCount"`
}

// Reasons systemd cannot be queried.
const (
	SystemdUnsupportedOS = "unsupported-os"
	SystemdNotInstalled  = "not-installed"
)

// SystemctlData is the data of a StatusSystemctl document.
type SystemctlData struct {
	Available         bool          `json:"available"`
	UnavailableReason *string       `json:"unavailableReason"`
	System            ServiceCounts `json:"system"`
	User              ServiceCounts `json:"user"`
}

// ServiceCounts counts the service units of one systemd manager.
type ServiceCounts struct {
	Running int `json:"running"`
	Failed  int `json:"failed"`
}

// GitData is the data of a StatusGit document.
type GitData struct {
	Installed  bool    `json:"installed"`
	UserName   *string `json:"userName"`
	UserEmail  *string `json:"userEmail"`
	CoreEditor *string `json:"coreEditor"`
}

// Transport protocols of a listening socket.
const (
	ProtocolTCP = "tcp"
	ProtocolUDP = "udp"
)

// PortsData is the data of a StatusPorts document.
type PortsData struct {
	TCPCount   int        `json:"tcpCount"`
	UDPCount   int        `json:"udpCount"`
	TotalCount int        `json:"totalCount"`
	Listeners  []Listener `json:"listeners"`
}

// Listener is one listening socket.
type Listener struct {
	Protocol string  `json:"protocol"`
	Address  string  `json:"address"`
	Port     *int    `json:"port"`
	Process  *string `json:"process"`
	PID      *int    `json:"pid"`
}

// CloudNativeData is the data of a StatusCloudNative document.
type CloudNativeData struct {
	CLIs []CloudCLI `json:"clis"`
}

// CloudCLI is one cloud provider's CLI. Profile names can identify an
// account, so only their count is carried.
type CloudCLI struct {
	Name             string  `json:"name"`
	Installed        bool    `json:"installed"`
	Configured       bool    `json:"configured"`
	Version          *string `json:"version"`
	KustomizeVersion *string `json:"kustomizeVersion"`
	ProfileCount     int     `json:"profileCount"`
	Connected        bool    `json:"connected"`
}

// CloudNativeAWSData is the data of a StatusCloudNativeAws document.
type CloudNativeAWSData struct {
	Installed bool         `json:"installed"`
	Version   *string      `json:"version"`
	Profiles  []AWSProfile `json:"profiles"`
}

// AWSProfile is one AWS CLI profile and the resources it can see.
type AWSProfile struct {
	Name          string      `json:"name"`
	Default       bool        `json:"default"`
	Connected     bool        `json:"connected"`
	DefaultRegion *string     `json:"defaultRegion"`
	Error         *string     `json:"error"`
	Regions       []AWSRegion `json:"regions"`
}

// AWSRegion is the resources found in one region.
type AWSRegion struct {
	Name          string        `json:"name"`
	Default       bool          `json:"default"`
	ResourceCount int64         `json:"resourceCount"`
	Resources     []AWSResource `json:"resources"`
}

// AWSResource counts the resources of one type.
type AWSResource struct {
	Type  string `json:"type"`
	Count int64  `json:"count"`
}

// BootstrapStatusData is the data of a BootstrapStatus document.
type BootstrapStatusData struct {
	Configured      bool               `json:"configured"`
	OperatingSystem string             `json:"operatingSystem"`
	Sections        []BootstrapSection `json:"sections"`
}

// BootstrapSection is one top-level bootstrap configuration.
type BootstrapSection struct {
	Name       string          `json:"name"`
	Configured bool            `json:"configured"`
	Report     []string        `json:"report"`
	NotInPlace []BootstrapStep `json:"notInPlace"`
}

// BootstrapStep is a step that is not in place, and why.
type BootstrapStep struct {
	Step   string `json:"step"`
	Reason string `json:"reason"`
}
