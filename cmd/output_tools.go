package cmd

import (
	"context"
	"strings"

	"github.com/aallbrig/allbctl/pkg/output"
)

// toolUpdates maps a tool at a version to the newer release that was found
// for it. A tool with no entry (or a nil one) is up to date as far as
// allbctl knows.
type toolUpdates map[versionQuery]*UpdateInfo

// lookupUpdates looks up the newer release of every query concurrently, at
// most statusProbeWorkers at a time. Queries without a version are skipped.
func lookupUpdates(ctx context.Context, queries []versionQuery) toolUpdates {
	asked := make([]versionQuery, 0, len(queries))
	for _, query := range queries {
		if query.Version != "" {
			asked = append(asked, query)
		}
	}

	found := mapConcurrently(ctx, statusProbeWorkers, asked, func(ctx context.Context, query versionQuery) *UpdateInfo {
		return checkVersionUpdate(ctx, query.Name, query.Version)
	})
	updates := make(toolUpdates, len(asked))
	for i, query := range asked {
		updates[query] = found[i]
	}
	return updates
}

// toolData describes a tool for a document. updateKey is the name the
// tool's update was looked up under.
func toolData(name string, installed bool, version, updateKey string, updates toolUpdates) output.Tool {
	return output.Tool{
		Name:      name,
		Installed: installed,
		Version:   output.String(version),
		Update:    updateData(updates[versionQuery{Name: updateKey, Version: version}]),
	}
}

// runtimeVersionNumber is the bare version number of a probed runtime, or
// "" when it is not installed or reports no version.
func runtimeVersionNumber(rt RuntimeInfo) string {
	if rt.Version == "" || rt.Version == steamInstalled {
		return ""
	}
	return extractVersionNumber(rt.Version)
}

// gatherRuntimesData probes every runtime and looks up their updates.
func gatherRuntimesData(ctx context.Context) output.RuntimesData {
	return runtimesData(probeRuntimesWithUpdates(ctx))
}

// probeRuntimesWithUpdates probes every runtime, installed or not, and
// looks up the newer release of each one that reports a version.
func probeRuntimesWithUpdates(ctx context.Context) ([]RuntimeInfo, toolUpdates) {
	probed := probeRuntimes(ctx)

	queries := make([]versionQuery, 0, len(probed))
	for _, rt := range probed {
		queries = append(queries, versionQuery{Name: rt.Name, Version: runtimeVersionNumber(rt)})
	}
	return probed, lookupUpdates(ctx, queries)
}

// runtimesInlineWithUpdates renders the value of the text output's
// "Runtimes:" line (see runtimesInlineWithHints) from runtimes that were
// already probed and updates that were already looked up.
func runtimesInlineWithUpdates(probed []RuntimeInfo, updates toolUpdates) string {
	installed := make([]RuntimeInfo, 0, len(probed))
	for _, rt := range probed {
		if rt.Version != "" {
			installed = append(installed, rt)
		}
	}
	return formatRuntimesInline(installed, func(name, version string) string {
		return formatUpdateArrow(version, updates[versionQuery{Name: name, Version: version}])
	})
}

// runtimesData converts the probed runtimes, installed or not, in order.
func runtimesData(probed []RuntimeInfo, updates toolUpdates) output.RuntimesData {
	runtimes := make([]output.Runtime, 0, len(probed))
	for _, rt := range probed {
		runtimes = append(runtimes, output.Runtime{
			Tool:     toolData(rt.Name, rt.Version != "", runtimeVersionNumber(rt), rt.Name, updates),
			Category: rt.Category,
		})
	}
	return output.RuntimesData{Runtimes: runtimes}
}

// gatherAIAgentsData reports on every AI coding assistant allbctl knows.
func gatherAIAgentsData(ctx context.Context) []output.Tool {
	detected := detectAIAgents(ctx)

	queries := make([]versionQuery, 0, len(detected))
	for _, agent := range detected {
		queries = append(queries, versionQuery(agent))
	}
	return aiAgentsData(aiAgentNames, detected, lookupUpdates(ctx, queries))
}

// aiAgentsData lists every name in names, marking those in detected as
// installed.
func aiAgentsData(names []string, detected []AIAgent, updates toolUpdates) []output.Tool {
	installed := make(map[string]AIAgent, len(detected))
	for _, agent := range detected {
		installed[agent.Name] = agent
	}

	tools := make([]output.Tool, 0, len(names))
	for _, name := range names {
		agent, found := installed[name]
		tools = append(tools, toolData(name, found, agent.Version, name, updates))
	}
	return tools
}

// managerDetection is one package or version manager allbctl looked for.
type managerDetection struct {
	// Category is the lower-cased label of the manager's category.
	Category string
	Spec     managerSpec
	// Version is "" when the manager is not installed or reports none.
	Version   string
	Installed bool
}

// probePackageManagers reports on every manager of categories, installed or
// not, reading the versions of the installed ones concurrently.
func probePackageManagers(ctx context.Context, categories []managerCategory) []managerDetection {
	var detections []managerDetection
	var getVersion []managerVersionFunc
	for _, category := range categories {
		for _, spec := range category.Specs {
			detections = append(detections, managerDetection{
				Category:  strings.ToLower(category.Label),
				Spec:      spec,
				Installed: spec.installed(),
			})
			getVersion = append(getVersion, category.GetVersion)
		}
	}

	indexes := make([]int, len(detections))
	for i := range detections {
		indexes[i] = i
	}
	versions := mapConcurrently(ctx, statusProbeWorkers, indexes, func(ctx context.Context, i int) string {
		if !detections[i].Installed {
			return ""
		}
		return getVersion[i](ctx, detections[i].Spec.Key)
	})
	for i := range detections {
		detections[i].Version = versions[i]
	}
	return detections
}

// gatherPackageManagersData reports on every package and version manager
// that applies to this operating system.
func gatherPackageManagersData(ctx context.Context) []output.PackageManager {
	detections := probePackageManagers(ctx, packageManagerCategories())

	queries := make([]versionQuery, 0, len(detections))
	for _, detection := range detections {
		queries = append(queries, versionQuery{Name: detection.Spec.Key, Version: detection.Version})
	}
	return packageManagersData(detections, lookupUpdates(ctx, queries))
}

// packageManagersData converts the detections, in order.
func packageManagersData(detections []managerDetection, updates toolUpdates) []output.PackageManager {
	managers := make([]output.PackageManager, 0, len(detections))
	for _, detection := range detections {
		managers = append(managers, output.PackageManager{
			Tool: toolData(detection.Spec.Label, detection.Installed, detection.Version, detection.Spec.Key, updates),

			Category: detection.Category,
		})
	}
	return managers
}
