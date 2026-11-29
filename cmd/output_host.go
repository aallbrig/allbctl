package cmd

import (
	"context"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/proc"
)

// networkData converts the gathered network details.
func networkData(details *NetworkDetails) output.NetworkData {
	data := output.NetworkData{
		InternetReachable: details.InternetOK,
		PublicIP:          output.String(details.PublicIP),
		DefaultGateway:    knownString(details.DefaultGateway),
		VPN:               output.VPN{Active: details.VPNActive},
		WiFi:              wifiData(details.WiFiDetails),
		DNS:               output.DNS{System: details.DNSServers, VPN: details.VPNDNSServers},
	}

	primary := ""
	if details.PrimaryIface != nil {
		primary = details.PrimaryIface.Name
		data.PrimaryInterface = &primary
	}
	if details.VPNActive && details.VPNInterface != nil {
		data.VPN.Interface = output.String(details.VPNInterface.Name)
		data.VPN.Gateway = output.String(details.VPNInterface.Gateway)
	}

	for _, iface := range details.Interfaces {
		data.Interfaces = append(data.Interfaces, output.Interface{
			Name:     iface.Name,
			IPv4:     output.String(iface.IP),
			Up:       iface.Status == ifaceStatusUp,
			Loopback: iface.IsLoopback,
			VPN:      iface.IsVPN,
			Primary:  primary != "" && iface.Name == primary,
		})
	}
	return data
}

// wifiData converts the WiFi details, turning the measurements the text
// output shows with their unit back into numbers.
func wifiData(wifi *WiFiInfo) *output.WiFi {
	if wifi == nil {
		return nil
	}
	data := &output.WiFi{
		SSID:         wifi.SSID,
		FrequencyGHz: leadingFloat(wifi.Frequency),
		Standard:     output.String(wifi.Standard),
		SignalDBm:    leadingInt(wifi.Signal),
		SpeedMbps:    leadingFloat(wifi.Speed),
	}
	if wifi.Quality != "" {
		quality := strings.ToLower(wifi.Quality)
		data.Quality = &quality
	}
	return data
}

// containerCLIs are the container runtimes `status containers` reports on.
var containerCLIs = []string{"docker", "podman"}

// containersData converts the containers report; a runtime that is not
// installed is listed as such.
func containersData(report containersReport) output.ContainersData {
	data := output.ContainersData{}
	for i, info := range []*ContainerInfo{report.Docker, report.Podman} {
		runtimeData := output.ContainerRuntime{Name: containerCLIs[i]}
		if info != nil {
			runtimeData.Installed = true
			runtimeData.RunningContainers = info.Running
			runtimeData.ImageCount = info.Images
			runtimeData.Images = info.ImagesList
		}
		data.Runtimes = append(data.Runtimes, runtimeData)
	}
	if report.Virt != nil && report.Virt.Virtualized {
		data.Virtualization = output.Virtualization{Virtualized: true, Type: output.String(report.Virt.VirtType)}
	}
	return data
}

// sshKeyTypePattern matches the "(ED25519)" that ends an `ssh-add -l` line.
var sshKeyTypePattern = regexp.MustCompile(`^(.*?)\s*\(([A-Za-z0-9-]+)\)$`)

// securityTools says which of the tools `status security` asks are
// installed.
type securityTools struct {
	SSHAdd bool
	GPG    bool
}

// securityData converts the key inventory. keyringSupported is whether the
// kernel keyring exists on this operating system.
func securityData(info *SecurityInfo, tools securityTools, keyringSupported bool) output.SecurityData {
	data := output.SecurityData{
		SSHAgent: output.SSHAgent{Installed: tools.SSHAdd},
		GPG:      output.GPG{Installed: tools.GPG},
		Keyring:  output.Keyring{Supported: keyringSupported, KeyCount: info.KeyringKeys},
	}

	for _, key := range info.SSHAgentKeys {
		sshKey := output.SSHKey{Fingerprint: key.Fingerprint, Comment: key.Comment}
		if bits, err := strconv.Atoi(key.Bits); err == nil && bits > 0 {
			sshKey.Bits = &bits
		}
		if match := sshKeyTypePattern.FindStringSubmatch(key.Comment); match != nil {
			sshKey.Comment, sshKey.Type = match[1], &match[2]
		}
		data.SSHAgent.Keys = append(data.SSHAgent.Keys, sshKey)
	}

	for _, key := range info.GPGPublicKeys {
		gpgKey := output.GPGKey{KeyID: key.Key, UserID: key.UserID}
		if algorithm, keyID, found := strings.Cut(key.Key, "/"); found {
			gpgKey.Algorithm, gpgKey.KeyID = output.String(algorithm), keyID
		}
		data.GPG.Keys = append(data.GPG.Keys, gpgKey)
	}
	return data
}

// gatherSecurityData gathers the key inventory for a document.
func gatherSecurityData(ctx context.Context) output.SecurityData {
	tools := securityTools{SSHAdd: proc.Exists(sshAddBinary), GPG: proc.Exists(gpgBinary)}
	return securityData(gatherSecurityInfo(ctx), tools, runtime.GOOS == goosLinux)
}

// systemctlData converts the service counts. info is nil when systemd
// cannot be queried, for the reason systemctlNotice gives for goos and
// installed.
func systemctlData(goos string, installed bool, info *SystemctlInfo) output.SystemctlData {
	switch {
	case goos != goosLinux:
		reason := output.SystemdUnsupportedOS
		return output.SystemctlData{UnavailableReason: &reason}
	case !installed || info == nil:
		reason := output.SystemdNotInstalled
		return output.SystemctlData{UnavailableReason: &reason}
	}
	return output.SystemctlData{
		Available: true,
		System:    output.ServiceCounts{Running: info.SystemRunning, Failed: info.SystemFailed},
		User:      output.ServiceCounts{Running: info.UserRunning, Failed: info.UserFailed},
	}
}

// gatherSystemctlData gathers the systemd service counts for a document.
func gatherSystemctlData(ctx context.Context) output.SystemctlData {
	installed := proc.Exists(systemctlBinary)
	if systemctlNotice(runtime.GOOS, installed) != "" {
		return systemctlData(runtime.GOOS, installed, nil)
	}
	return systemctlData(runtime.GOOS, installed, gatherSystemctlInfo(ctx))
}

// gitData converts the global git settings; info is nil when git is not
// installed.
func gitData(info *GitConfigInfo) output.GitData {
	if info == nil {
		return output.GitData{}
	}
	return output.GitData{
		Installed:  true,
		UserName:   output.String(info.UserName),
		UserEmail:  output.String(info.UserEmail),
		CoreEditor: output.String(info.CoreEditor),
	}
}

// gatherGitData gathers the global git settings for a document.
func gatherGitData(ctx context.Context) output.GitData {
	if !proc.Exists(gitBinary) {
		return gitData(nil)
	}
	return gitData(gatherGitConfigInfo(ctx))
}
