package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aallbrig/allbctl/pkg/cache"
	"github.com/aallbrig/allbctl/pkg/proc"
)

// hardwareInfo names the machine allbctl runs on: who made it and which
// model it is. Any part may be "" when the machine does not say.
type hardwareInfo struct {
	// Vendor is the manufacturer: "Apple", "Dell Inc.", "LENOVO".
	Vendor string
	// Model is the name the machine is sold under: "MacBook Pro",
	// "XPS 13 9310", "Raspberry Pi 4 Model B Rev 1.4".
	Model string
	// ModelID is the manufacturer's identifier of the model where that is
	// something else than its name: "Mac15,9", "20XW00FPUS".
	ModelID string
}

// label renders the "Hardware:" value: "Apple MacBook Pro (Mac15,9)". It is
// statusUnknown when nothing is known.
func (h hardwareInfo) label() string {
	name := h.Model
	if name == "" {
		name = h.ModelID
	} else if h.ModelID != "" && h.ModelID != h.Model {
		name += " (" + h.ModelID + ")"
	}

	// "Apple Apple ..." and "Microsoft Corporation Microsoft Surface" read badly.
	vendor := h.Vendor
	if vendor != "" && strings.HasPrefix(strings.ToLower(name), strings.ToLower(firstWord(vendor))) {
		vendor = ""
	}
	if label := strings.TrimSpace(vendor + " " + name); label != "" {
		return label
	}
	return statusUnknown
}

// firstWord returns s up to its first space.
func firstWord(s string) string {
	word, _, _ := strings.Cut(s, " ")
	return word
}

// firmwarePlaceholders are what firmware reports for a field its vendor
// never filled in. They say nothing about the machine.
var firmwarePlaceholders = map[string]struct{}{
	"to be filled by o.e.m.": {},
	"system manufacturer":    {},
	"system product name":    {},
	"system version":         {},
	"default string":         {},
	"not specified":          {},
	"not applicable":         {},
	"none":                   {},
	"unknown":                {},
	"o.e.m.":                 {},
	"oem":                    {},
	"invalid":                {},
}

// firmwareValue cleans one identification string read from firmware:
// surrounding whitespace and NULs go (device-tree strings end in one), and
// a placeholder becomes "".
func firmwareValue(raw string) string {
	value := strings.TrimSpace(strings.Trim(raw, "\x00"))
	if _, placeholder := firmwarePlaceholders[strings.ToLower(value)]; placeholder {
		return ""
	}
	return value
}

// hardwareProbes is the host access hardware detection needs. Tests answer
// with fixed samples.
type hardwareProbes struct {
	goos string
	// readFile returns the content of a file, or "" when it cannot be read.
	readFile func(path string) string
	// output runs a command and returns its standard output, or "".
	output func(ctx context.Context, name string, args ...string) string
	// macModelName returns the marketing name of the Mac with the given
	// model identifier, or "".
	macModelName func(ctx context.Context, modelID string) string
	// windowsSystem returns the JSON of the Win32_ComputerSystem instance,
	// or "".
	windowsSystem func(ctx context.Context) string
}

// hostHardwareProbes asks this machine.
func hostHardwareProbes() hardwareProbes {
	return hardwareProbes{
		goos: hostGOOS,
		readFile: func(path string) string {
			content, err := os.ReadFile(filepath.Clean(path))
			if err != nil {
				return ""
			}
			return string(content)
		},
		output: func(ctx context.Context, name string, args ...string) string {
			out, err := proc.OutputString(ctx, name, args...)
			if err != nil {
				return ""
			}
			return out
		},
		macModelName:  cachedMacModelName,
		windowsSystem: cachedWindowsComputerSystem,
	}
}

// gatherHardware identifies the machine allbctl runs on.
func gatherHardware(ctx context.Context) hardwareInfo {
	return detectHardware(ctx, hostHardwareProbes())
}

// detectHardware identifies the machine behind probes.
func detectHardware(ctx context.Context, probes hardwareProbes) hardwareInfo {
	switch probes.goos {
	case goosDarwin:
		return macHardware(ctx, probes)
	case goosWindows:
		return parseWindowsComputerSystem(probes.windowsSystem(ctx))
	default:
		return linuxHardware(probes.readFile)
	}
}

// Where Linux exposes the machine's identity: the SMBIOS/DMI table on PCs
// and servers, the device tree on ARM boards such as the Raspberry Pi.
const (
	dmiDir = "/sys/devices/virtual/dmi/id/"

	dmiSysVendor      = dmiDir + "sys_vendor"
	dmiProductName    = dmiDir + "product_name"
	dmiProductVersion = dmiDir + "product_version"
	dmiBoardVendor    = dmiDir + "board_vendor"
	dmiBoardName      = dmiDir + "board_name"
)

// deviceTreeModelPaths hold the board's model string, NUL-terminated.
var deviceTreeModelPaths = []string{
	"/proc/device-tree/model",
	"/sys/firmware/devicetree/base/model",
}

// linuxHardware reads the machine's identity from sysfs. It is empty where
// neither DMI nor a device tree exists (WSL 1, some containers).
func linuxHardware(readFile func(path string) string) hardwareInfo {
	read := func(path string) string { return firmwareValue(readFile(path)) }

	info := hardwareInfo{Vendor: read(dmiSysVendor), Model: read(dmiProductName)}
	// Lenovo puts the machine type ("20XW00FPUS") in product_name and the
	// name it is sold under ("ThinkPad X1 Carbon Gen 9") in product_version.
	if version := read(dmiProductVersion); version != "" && strings.EqualFold(info.Vendor, "lenovo") && info.Model != "" {
		info.Model, info.ModelID = version, info.Model
	}
	if info.Model != "" {
		return info
	}

	// A self-built PC names its mainboard, not a system.
	if board := read(dmiBoardName); board != "" {
		return hardwareInfo{Vendor: firstNonEmpty(read(dmiBoardVendor), info.Vendor), Model: board}
	}

	for _, path := range deviceTreeModelPaths {
		if model := read(path); model != "" {
			return hardwareInfo{Model: model}
		}
	}
	return hardwareInfo{Vendor: info.Vendor}
}

const (
	appleVendor = "Apple"

	// macHardwareProbeTimeout bounds system_profiler, which only adds the
	// marketing name to the model identifier.
	macHardwareProbeTimeout = 3 * time.Second
)

// macHardware reads the model identifier ("Mac15,9") from sysctl and looks
// up the name the model is sold under ("MacBook Pro").
func macHardware(ctx context.Context, probes hardwareProbes) hardwareInfo {
	info := hardwareInfo{Vendor: appleVendor, ModelID: firmwareValue(probes.output(ctx, "sysctl", "-n", "hw.model"))}
	if info.ModelID == "" {
		return info
	}
	info.Model = probes.macModelName(ctx, info.ModelID)
	return info
}

// systemProfilerHardware is the part of `system_profiler SPHardwareDataType
// -json` that names the machine. The report also holds its serial number
// and hardware UUID; those are deliberately not decoded.
type systemProfilerHardware struct {
	Hardware []struct {
		MachineName  string `json:"machine_name"`
		MachineModel string `json:"machine_model"`
	} `json:"SPHardwareDataType"`
}

// parseSystemProfilerHardware returns the marketing name and the model
// identifier from `system_profiler SPHardwareDataType -json`.
func parseSystemProfilerHardware(output string) (name, modelID string) {
	var report systemProfilerHardware
	if err := json.Unmarshal([]byte(output), &report); err != nil || len(report.Hardware) == 0 {
		return "", ""
	}
	return firmwareValue(report.Hardware[0].MachineName), firmwareValue(report.Hardware[0].MachineModel)
}

// hostFactTTL is how long a fact about the machine that cannot change
// without the machine changing is served from the cache.
const hostFactTTL = 30 * 24 * time.Hour

const (
	answerKindMacModelName   = "mac-model-name"
	answerKindWindowsMachine = "windows-computer-system"
	hostFactFormat           = "v1"
)

// userHostFactCacheDir is <user cache dir>/allbctl/host.
func userHostFactCacheDir() (string, error) {
	base, err := cache.UserDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "allbctl", "host"), nil
}

// hostFactAnswers caches facts about the machine itself. --refresh, which
// is about updates, does not apply to them.
var hostFactAnswers = newAnswerCache(userHostFactCacheDir, time.Now, func() bool { return false })

// cachedMacModelName asks system_profiler for the marketing name of this
// Mac once per model identifier: the name of a model never changes, and
// system_profiler is slow.
func cachedMacModelName(ctx context.Context, modelID string) string {
	query := answerQuery{Kind: answerKindMacModelName, Name: modelID, Version: hostFactFormat, TTL: hostFactTTL}
	name, err := cachedAnswerFor(ctx, hostFactAnswers, query, func(ctx context.Context) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, macHardwareProbeTimeout)
		defer cancel()

		out, err := proc.Output(ctx, "system_profiler", "SPHardwareDataType", "-json")
		if err != nil {
			return "", fmt.Errorf("asking system_profiler for the hardware overview: %w", err)
		}
		name, _ := parseSystemProfilerHardware(string(out))
		return name, nil
	})
	if err != nil {
		return ""
	}
	return name
}

// Win32_ComputerSystem and the properties that name the machine.
const (
	computerSystemClass        = "Win32_ComputerSystem"
	computerSystemManufacturer = "Manufacturer"
	computerSystemModel        = "Model"
)

// windowsComputerSystem is one Win32_ComputerSystem instance.
type windowsComputerSystem struct {
	Manufacturer string `json:"Manufacturer"`
	Model        string `json:"Model"`
}

// parseWindowsComputerSystem reads the manufacturer and model from the
// JSON PowerShell prints for Win32_ComputerSystem.
func parseWindowsComputerSystem(output string) hardwareInfo {
	systems, err := decodePowerShellJSON[windowsComputerSystem](output)
	if err != nil || len(systems) == 0 {
		return hardwareInfo{}
	}
	return hardwareInfo{Vendor: firmwareValue(systems[0].Manufacturer), Model: firmwareValue(systems[0].Model)}
}

// cachedWindowsComputerSystem asks PowerShell for Win32_ComputerSystem once
// per host name: starting PowerShell costs more than everything else the
// summary needs, and the answer does not change.
func cachedWindowsComputerSystem(ctx context.Context) string {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = ""
	}
	query := answerQuery{Kind: answerKindWindowsMachine, Name: hostname, Version: hostFactFormat, TTL: hostFactTTL}
	out, err := cachedAnswerFor(ctx, hostFactAnswers, query, func(ctx context.Context) (string, error) {
		out, ok := cimInstancesJSON(ctx, computerSystemClass, computerSystemManufacturer, computerSystemModel)
		if !ok {
			return "", fmt.Errorf("querying %s", computerSystemClass)
		}
		return strings.TrimSpace(out), nil
	})
	if err != nil {
		return ""
	}
	return out
}
