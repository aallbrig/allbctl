package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/proc"
	"github.com/aallbrig/allbctl/pkg/redact"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// cloudNativeData lists every CLI in names, marking those in detected as
// installed. Profile names can identify an account, so only their count is
// carried over, as in the text output.
func cloudNativeData(names []string, detected []CloudCLIInfo) output.CloudNativeData {
	installed := make(map[string]CloudCLIInfo, len(detected))
	for _, cli := range detected {
		installed[cli.Name] = cli
	}

	clis := make([]output.CloudCLI, 0, len(names))
	for _, name := range names {
		cli, found := installed[name]
		clis = append(clis, output.CloudCLI{
			Name:             name,
			Installed:        found,
			Configured:       cli.Configured,
			Version:          output.String(cli.Version),
			KustomizeVersion: output.String(cli.KustomizeVersion),
			ProfileCount:     cli.ProfileCount,
			Connected:        cli.Connected,
		})
	}
	return output.CloudNativeData{CLIs: clis}
}

// cloudCLINames names the supported cloud CLIs in display order.
func cloudCLINames() []string {
	names := make([]string, 0, len(cloudCLIs))
	for _, cli := range cloudCLIs {
		names = append(names, cli.name)
	}
	return names
}

// gatherCloudNativeData interrogates the cloud CLIs for a document.
func gatherCloudNativeData(ctx context.Context) output.CloudNativeData {
	return cloudNativeData(cloudCLINames(), detectCloudCLIs(ctx))
}

// awsProfileNotFoundError is the failure of asking for a profile that is
// not configured.
func awsProfileNotFoundError(wanted string, available []string) error {
	return fmt.Errorf("AWS profile %q not found (available: %s)", wanted, strings.Join(available, ", "))
}

// gatherAWSData gathers what `status cloud-native aws` reports. Like the
// text output, it fails when --profile names a profile that is not
// configured.
func gatherAWSData(ctx context.Context, query awsQuery) (output.CloudNativeAWSData, error) {
	if !proc.Exists(cliAWS) {
		telemetry.Logger.InfoContext(ctx, "status.cloud-native.aws", "available", false)
		return awsData(false, "", nil), nil
	}

	version := getCloudCLIVersion(ctx, cliAWS)
	allProfiles := getAWSProfiles(ctx)
	profiles, found := selectAWSProfiles(allProfiles, query.Profile)
	if len(allProfiles) > 0 && !found {
		return output.CloudNativeAWSData{}, awsProfileNotFoundError(query.Profile, allProfiles)
	}
	telemetry.Logger.InfoContext(ctx, "status.cloud-native.aws",
		"available", true,
		"version", version,
		"profile_count", len(profiles),
	)

	// The default profile is only worth pointing out among several.
	defaultProfile := ""
	if len(profiles) > 1 {
		defaultProfile = getDefaultAWSProfile()
	}
	reports := mapConcurrently(ctx, statusProbeWorkers, profiles, func(ctx context.Context, profile string) awsProfileReport {
		return gatherAWSProfileReport(ctx, profile, profile == defaultProfile, query.Region)
	})
	return awsData(true, version, reports), nil
}

// awsData converts the profile reports. AWS account IDs are masked in the
// two free-text fields that can carry one: the profile name and the error.
func awsData(installed bool, version string, reports []awsProfileReport) output.CloudNativeAWSData {
	data := output.CloudNativeAWSData{Installed: installed, Version: output.String(version)}
	for _, report := range reports {
		profile := output.AWSProfile{
			Name:          redact.AWSAccountIDs(report.Profile),
			Default:       report.IsDefault,
			Connected:     report.Connected,
			DefaultRegion: output.String(report.DefaultRegion),
		}
		if report.ConfigErr != nil {
			profile.Error = output.String(redact.AWSAccountIDs(report.ConfigErr.Error()))
		}
		for _, region := range report.Regions {
			profile.Regions = append(profile.Regions, awsRegionData(region))
		}
		data.Profiles = append(data.Profiles, profile)
	}
	return data
}

// awsRegionData converts one region's resource counts, ordered by type.
func awsRegionData(region awsRegionReport) output.AWSRegion {
	data := output.AWSRegion{Name: region.Region, Default: region.IsDefault, ResourceCount: region.total()}
	for _, resource := range sortedResourceCounts(region.Counts) {
		data.Resources = append(data.Resources, output.AWSResource{Type: resource.ResourceType, Count: resource.Count})
	}
	return data
}
