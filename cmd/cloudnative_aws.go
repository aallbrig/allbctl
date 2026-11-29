package cmd

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/resourcegroupstaggingapi"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/aallbrig/allbctl/pkg/proc"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

const (
	// awsDefaultProfile is the profile the AWS CLI uses when none is named.
	awsDefaultProfile = "default"
	// awsUnknownResourceType labels a resource whose ARN cannot be parsed.
	awsUnknownResourceType = "Unknown"
	// awsResourcesPerPage is the Resource Groups Tagging API's maximum page size.
	awsResourcesPerPage = 100
)

// fallbackAWSRegions is used when the region list cannot be fetched from
// EC2 (for example when the profile has no region or lacks permission).
var fallbackAWSRegions = []string{
	"us-east-1",
	"us-east-2",
	"us-west-1",
	"us-west-2",
	"af-south-1",
	"ap-east-1",
	"ap-south-1",
	"ap-south-2",
	"ap-southeast-1",
	"ap-southeast-2",
	"ap-southeast-3",
	"ap-southeast-4",
	"ap-northeast-1",
	"ap-northeast-2",
	"ap-northeast-3",
	"ca-central-1",
	"eu-central-1",
	"eu-central-2",
	"eu-west-1",
	"eu-west-2",
	"eu-west-3",
	"eu-south-1",
	"eu-south-2",
	"eu-north-1",
	"il-central-1",
	"me-south-1",
	"me-central-1",
	"sa-east-1",
}

// awsQuery narrows `status cloud-native aws`; an empty field means "all".
type awsQuery struct {
	Profile string
	Region  string
}

// AWSResourceCount holds resource count information
type AWSResourceCount struct {
	ResourceType string
	Count        int64
}

// awsRegionReport is the resources found in one region.
type awsRegionReport struct {
	Region    string
	IsDefault bool
	// Counts maps a resource type such as "ec2::instance" to how many exist.
	Counts map[string]int64
}

// total is the number of resources of any type in the region.
func (r awsRegionReport) total() int64 {
	total := int64(0)
	for _, count := range r.Counts {
		total += count
	}
	return total
}

// awsProfileReport is everything shown for one AWS profile.
type awsProfileReport struct {
	Profile       string
	IsDefault     bool
	Connected     bool
	DefaultRegion string
	// ConfigErr is set when the SDK could not load the profile.
	ConfigErr error
	// Regions lists only regions that contain resources.
	Regions []awsRegionReport
}

// awsRegionRe is the shape of an AWS region name in every partition: a
// partition or geography prefix, one or more area words and a number, as in
// us-east-1, ap-southeast-2, us-gov-west-1 and eusc-de-east-1.
var awsRegionRe = regexp.MustCompile(`^[a-z]{2,4}(-[a-z]{2,12}){1,3}-[0-9]{1,2}$`)

// validateAWSRegion rejects a --region value that cannot be a region name,
// before it is handed to the AWS CLI or SDK. Whether a well-formed name is
// a region the account can use is for AWS to say. The empty string, meaning
// every region, is valid.
func validateAWSRegion(region string) error {
	if region == "" || awsRegionRe.MatchString(region) {
		return nil
	}
	return usageErrorf("invalid --region %q: expected an AWS region name such as us-east-1", region)
}

// resourceTagger is the part of the Resource Groups Tagging API client
// used to enumerate resources.
type resourceTagger interface {
	GetResources(
		ctx context.Context,
		params *resourcegroupstaggingapi.GetResourcesInput,
		optFns ...func(*resourcegroupstaggingapi.Options),
	) (*resourcegroupstaggingapi.GetResourcesOutput, error)
}

// printAWSDetails prints detailed AWS resource information. It returns an
// error when --profile names a profile that is not configured: reporting on
// nothing and exiting 0 would hide the typo from a script.
func printAWSDetails(ctx context.Context, query awsQuery) error {
	if !proc.Exists(cliAWS) {
		fmt.Println(notInstalledNotice(cliAWS))
		telemetry.Logger.InfoContext(ctx, "status.cloud-native.aws", "available", false)
		return nil
	}

	version := getCloudCLIVersion(ctx, cliAWS)
	if version != "" {
		fmt.Printf("AWS CLI: %s\n\n", version)
	}

	allProfiles := getAWSProfiles(ctx)
	if len(allProfiles) == 0 {
		fmt.Println("No AWS profiles configured")
		telemetry.Logger.InfoContext(ctx, "status.cloud-native.aws",
			"available", true,
			"version", version,
			"profile_count", 0,
		)
		return nil
	}

	profiles, found := selectAWSProfiles(allProfiles, query.Profile)
	if !found {
		return fmt.Errorf("AWS profile %q not found (available: %s)", query.Profile, strings.Join(allProfiles, ", "))
	}

	fmt.Printf("Profiles: %d\n", len(profiles))

	telemetry.Logger.InfoContext(ctx, "status.cloud-native.aws",
		"available", true,
		"version", version,
		"profile_count", len(profiles),
	)
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.Bool("aws.available", true),
		attribute.Int("aws.profile_count", len(profiles)),
	)

	printAWSProfileReports(ctx, profiles, query.Region)
	return nil
}

// selectAWSProfiles applies the --profile filter. It reports false when a
// profile was asked for that is not configured.
func selectAWSProfiles(allProfiles []string, wanted string) ([]string, bool) {
	if wanted == "" {
		return allProfiles, true
	}
	if !slices.Contains(allProfiles, wanted) {
		return nil, false
	}
	return []string{wanted}, true
}

// printAWSProfileReports gathers every profile concurrently and prints
// each profile's block whole, in the order the profiles were given, as
// soon as it and the ones before it are ready.
func printAWSProfileReports(ctx context.Context, profiles []string, region string) {
	// The default profile is only worth pointing out among several.
	defaultProfile := ""
	if len(profiles) > 1 {
		defaultProfile = getDefaultAWSProfile()
	}

	pending := make([]chan awsProfileReport, len(profiles))
	for i, profile := range profiles {
		pending[i] = make(chan awsProfileReport, 1)
		go func() {
			pending[i] <- gatherAWSProfileReport(ctx, profile, profile == defaultProfile, region)
		}()
	}
	for _, report := range pending {
		fmt.Print(formatAWSProfileReport(<-report))
	}
}

// getDefaultAWSProfile returns the default AWS profile name
func getDefaultAWSProfile() string {
	if profile := strings.TrimSpace(os.Getenv("AWS_PROFILE")); profile != "" {
		return profile
	}
	return awsDefaultProfile
}

// getDefaultRegionForProfile returns the default region for a specific AWS profile
func getDefaultRegionForProfile(ctx context.Context, profile string) string {
	region, err := proc.OutputString(ctx, cliAWS, "configure", "get", "region", "--profile", profile)
	if err != nil {
		return ""
	}
	return region
}

// gatherAWSProfileReport checks one profile's credentials and, when they
// work, counts its resources in onlyRegion (or in every region when
// onlyRegion is empty).
func gatherAWSProfileReport(ctx context.Context, profile string, isDefault bool, onlyRegion string) awsProfileReport {
	report := awsProfileReport{
		Profile:   profile,
		IsDefault: isDefault,
		Connected: checkAWSProfileConnectivity(ctx, profile),
	}
	if !report.Connected {
		return report
	}

	report.DefaultRegion = getDefaultRegionForProfile(ctx, profile)

	cfg, err := config.LoadDefaultConfig(ctx, config.WithSharedConfigProfile(profile))
	if err != nil {
		report.ConfigErr = err
		return report
	}

	regions := []string{onlyRegion}
	if onlyRegion == "" {
		regions = getAWSRegions(ctx, cfg)
	}
	report.Regions = gatherAWSRegionReports(ctx, cfg, regions, report.DefaultRegion)
	return report
}

// gatherAWSRegionReports counts resources in each region concurrently and
// returns the regions that have any, in the order given.
func gatherAWSRegionReports(ctx context.Context, cfg aws.Config, regions []string, defaultRegion string) []awsRegionReport {
	counts := make([]map[string]int64, len(regions))
	var wg sync.WaitGroup
	for i, region := range regions {
		wg.Go(func() {
			client := resourcegroupstaggingapi.NewFromConfig(cfg, func(o *resourcegroupstaggingapi.Options) {
				o.Region = region
			})
			// Regions that error (not opted in, no permission, service
			// unavailable) are skipped silently.
			if regionCounts, err := countAWSResourcesByType(ctx, client); err == nil {
				counts[i] = regionCounts
			}
		})
	}
	wg.Wait()

	var reports []awsRegionReport
	for i, region := range regions {
		report := awsRegionReport{Region: region, IsDefault: region == defaultRegion, Counts: counts[i]}
		if report.total() > 0 {
			reports = append(reports, report)
		}
	}
	return reports
}

// getAWSRegions returns list of AWS regions to check
func getAWSRegions(ctx context.Context, cfg aws.Config) []string {
	// Try to get all regions dynamically from EC2
	result, err := ec2.NewFromConfig(cfg).DescribeRegions(ctx, &ec2.DescribeRegionsInput{
		AllRegions: aws.Bool(true),
	})
	if err != nil || len(result.Regions) == 0 {
		return fallbackAWSRegions
	}

	regions := make([]string, 0, len(result.Regions))
	for _, region := range result.Regions {
		if region.RegionName != nil {
			regions = append(regions, *region.RegionName)
		}
	}
	return regions
}

// countAWSResourcesByType pages through every resource the Resource Groups
// Tagging API reports for the client's region and counts them by type.
func countAWSResourcesByType(ctx context.Context, client resourceTagger) (map[string]int64, error) {
	counts := make(map[string]int64)
	var paginationToken *string

	for {
		resp, err := client.GetResources(ctx, &resourcegroupstaggingapi.GetResourcesInput{
			PaginationToken:     paginationToken,
			ResourcesPerPage:    aws.Int32(awsResourcesPerPage),
			ResourceTypeFilters: []string{}, // Empty means all resource types
		})
		if err != nil {
			return nil, err
		}

		for _, resource := range resp.ResourceTagMappingList {
			if resource.ResourceARN != nil {
				counts[extractResourceTypeFromARN(*resource.ResourceARN)]++
			}
		}

		if resp.PaginationToken == nil || *resp.PaginationToken == "" {
			return counts, nil
		}
		paginationToken = resp.PaginationToken
	}
}

// extractResourceTypeFromARN extracts the resource type from an ARN
// ARN format: arn:partition:service:region:account-id:resource-type/resource-id
func extractResourceTypeFromARN(arn string) string {
	parts := strings.Split(arn, ":")
	if len(parts) < 6 {
		return awsUnknownResourceType
	}

	service := parts[2]
	resourceType, _, _ := strings.Cut(parts[5], "/")
	return service + "::" + resourceType
}

// sortedResourceCounts returns the non-zero counts ordered by resource type.
func sortedResourceCounts(counts map[string]int64) []AWSResourceCount {
	sorted := make([]AWSResourceCount, 0, len(counts))
	for resourceType, count := range counts {
		if count > 0 {
			sorted = append(sorted, AWSResourceCount{ResourceType: resourceType, Count: count})
		}
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ResourceType < sorted[j].ResourceType })
	return sorted
}

// formatAWSProfileReport renders one profile's block of `status
// cloud-native aws`.
func formatAWSProfileReport(report awsProfileReport) string {
	var b strings.Builder

	header := "Profile: " + report.Profile
	if report.IsDefault {
		header += " (default)"
	}
	connectStatus := "✗"
	if report.Connected {
		connectStatus = "✓"
	}
	fmt.Fprintf(&b, "\n%s [%s]\n", header, connectStatus)

	if !report.Connected {
		b.WriteString("  Unable to connect to AWS with this profile\n")
		return b.String()
	}

	if report.DefaultRegion != "" {
		fmt.Fprintf(&b, "  Default region: %s\n", report.DefaultRegion)
	}
	if report.ConfigErr != nil {
		fmt.Fprintf(&b, "  Error loading config: %v\n", report.ConfigErr)
		return b.String()
	}

	for _, region := range report.Regions {
		b.WriteString(formatAWSRegionReport(region))
	}
	return b.String()
}

// formatAWSRegionReport renders one region's resource counts, or "" for a
// region with no resources.
func formatAWSRegionReport(region awsRegionReport) string {
	total := region.total()
	if total == 0 {
		return ""
	}

	var b strings.Builder
	label := "  Region: " + region.Region
	if region.IsDefault {
		label += " (default)"
	}
	fmt.Fprintf(&b, "%s (Total: %d resources)\n", label, total)
	for _, resource := range sortedResourceCounts(region.Counts) {
		fmt.Fprintf(&b, "    %s: %d\n", resource.ResourceType, resource.Count)
	}
	return b.String()
}
