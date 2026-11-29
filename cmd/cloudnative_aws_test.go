package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/resourcegroupstaggingapi"
	"github.com/aws/aws-sdk-go-v2/service/resourcegroupstaggingapi/types"
)

// fakeTagger serves canned pages of ARNs, keyed by pagination token ("" is
// the first page), and records how often it was called.
type fakeTagger struct {
	pages map[string]fakePage
	err   error
	calls int
}

type fakePage struct {
	arns []string
	next string
}

func (f *fakeTagger) GetResources(
	_ context.Context,
	params *resourcegroupstaggingapi.GetResourcesInput,
	_ ...func(*resourcegroupstaggingapi.Options),
) (*resourcegroupstaggingapi.GetResourcesOutput, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}

	page := f.pages[aws.ToString(params.PaginationToken)]
	output := &resourcegroupstaggingapi.GetResourcesOutput{PaginationToken: aws.String(page.next)}
	for _, arn := range page.arns {
		output.ResourceTagMappingList = append(output.ResourceTagMappingList, types.ResourceTagMapping{ResourceARN: aws.String(arn)})
	}
	// The API also returns entries without an ARN; they must be ignored.
	output.ResourceTagMappingList = append(output.ResourceTagMappingList, types.ResourceTagMapping{})
	return output, nil
}

func TestCountAWSResourcesByType(t *testing.T) {
	t.Run("follows pagination and groups by type", func(t *testing.T) {
		tagger := &fakeTagger{pages: map[string]fakePage{
			"": {
				arns: []string{
					"arn:aws:ec2:us-east-1:000000000000:instance/i-00000000000000001",
					"arn:aws:ec2:us-east-1:000000000000:instance/i-00000000000000002",
				},
				next: "page-2",
			},
			"page-2": {
				arns: []string{
					"arn:aws:ec2:us-east-1:000000000000:volume/vol-00000000000000001",
					"arn:aws:lambda:us-east-1:000000000000:function/example",
				},
			},
		}}

		counts, err := countAWSResourcesByType(t.Context(), tagger)
		if err != nil {
			t.Fatalf("countAWSResourcesByType() error = %v", err)
		}
		if tagger.calls != 2 {
			t.Errorf("GetResources called %d times, want 2", tagger.calls)
		}

		want := map[string]int64{"ec2::instance": 2, "ec2::volume": 1, "lambda::function": 1}
		if len(counts) != len(want) {
			t.Fatalf("counts = %v, want %v", counts, want)
		}
		for resourceType, count := range want {
			if counts[resourceType] != count {
				t.Errorf("counts[%q] = %d, want %d", resourceType, counts[resourceType], count)
			}
		}
	})

	t.Run("empty region", func(t *testing.T) {
		counts, err := countAWSResourcesByType(t.Context(), &fakeTagger{})
		if err != nil || len(counts) != 0 {
			t.Errorf("countAWSResourcesByType() = (%v, %v), want (empty, nil)", counts, err)
		}
	})

	t.Run("API errors are returned", func(t *testing.T) {
		wantErr := errors.New("access denied")
		_, err := countAWSResourcesByType(t.Context(), &fakeTagger{err: wantErr})
		if !errors.Is(err, wantErr) {
			t.Errorf("countAWSResourcesByType() error = %v, want %v", err, wantErr)
		}
	})
}

func TestSelectAWSProfiles(t *testing.T) {
	all := []string{"default", "staging", "production"}

	t.Run("no filter keeps every profile", func(t *testing.T) {
		got, found := selectAWSProfiles(all, "")
		if !found {
			t.Fatal("selectAWSProfiles() reported not found without a filter")
		}
		assertStrings(t, got, all)
	})

	t.Run("filter narrows to one profile", func(t *testing.T) {
		got, found := selectAWSProfiles(all, "staging")
		if !found {
			t.Fatal("selectAWSProfiles() did not find a configured profile")
		}
		assertStrings(t, got, []string{"staging"})
	})

	t.Run("unknown profile is reported", func(t *testing.T) {
		if got, found := selectAWSProfiles(all, "missing"); found || got != nil {
			t.Errorf("selectAWSProfiles() = (%v, %v), want (nil, false)", got, found)
		}
	})
}

func TestGetDefaultAWSProfile(t *testing.T) {
	t.Run("falls back to default", func(t *testing.T) {
		t.Setenv("AWS_PROFILE", "")
		if got := getDefaultAWSProfile(); got != "default" {
			t.Errorf("getDefaultAWSProfile() = %q, want %q", got, "default")
		}
	})

	t.Run("honours AWS_PROFILE", func(t *testing.T) {
		t.Setenv("AWS_PROFILE", " staging ")
		if got := getDefaultAWSProfile(); got != "staging" {
			t.Errorf("getDefaultAWSProfile() = %q, want %q", got, "staging")
		}
	})
}

func TestSortedResourceCounts(t *testing.T) {
	got := sortedResourceCounts(map[string]int64{"s3::example": 1, "ec2::volume": 3, "ec2::instance": 2, "sqs::gone": 0})
	want := []AWSResourceCount{
		{ResourceType: "ec2::instance", Count: 2},
		{ResourceType: "ec2::volume", Count: 3},
		{ResourceType: "s3::example", Count: 1},
	}

	if len(got) != len(want) {
		t.Fatalf("sortedResourceCounts() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("sortedResourceCounts()[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestAWSRegionReportTotal(t *testing.T) {
	if got := (awsRegionReport{Counts: map[string]int64{"ec2::instance": 2, "ec2::volume": 3}}).total(); got != 5 {
		t.Errorf("total() = %d, want 5", got)
	}
	if got := (awsRegionReport{}).total(); got != 0 {
		t.Errorf("total() = %d, want 0 for a region that could not be queried", got)
	}
}

func TestFormatAWSProfileReport(t *testing.T) {
	tests := []struct {
		name   string
		report awsProfileReport
		want   []string
	}{
		{
			name:   "credentials do not work",
			report: awsProfileReport{Profile: "staging"},
			want: []string{
				"",
				"Profile: staging [✗]",
				"  Unable to connect to AWS with this profile",
			},
		},
		{
			name: "default profile with resources in two regions",
			report: awsProfileReport{
				Profile:       "default",
				IsDefault:     true,
				Connected:     true,
				DefaultRegion: "us-east-1",
				Regions: []awsRegionReport{
					{Region: "us-east-1", IsDefault: true, Counts: map[string]int64{"ec2::volume": 3, "ec2::instance": 2}},
					{Region: "eu-west-1", Counts: map[string]int64{"lambda::function": 1}},
				},
			},
			want: []string{
				"",
				"Profile: default (default) [✓]",
				"  Default region: us-east-1",
				"  Region: us-east-1 (default) (Total: 5 resources)",
				"    ec2::instance: 2",
				"    ec2::volume: 3",
				"  Region: eu-west-1 (Total: 1 resources)",
				"    lambda::function: 1",
			},
		},
		{
			name:   "connected profile with no region and no resources",
			report: awsProfileReport{Profile: "empty", Connected: true},
			want: []string{
				"",
				"Profile: empty [✓]",
			},
		},
		{
			name: "SDK configuration error",
			report: awsProfileReport{
				Profile:       "broken",
				Connected:     true,
				DefaultRegion: "us-west-2",
				ConfigErr:     errors.New("failed to get shared config profile, broken"),
			},
			want: []string{
				"",
				"Profile: broken [✓]",
				"  Default region: us-west-2",
				"  Error loading config: failed to get shared config profile, broken",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertText(t, formatAWSProfileReport(tt.report), strings.Join(tt.want, "\n")+"\n")
		})
	}
}

func TestFormatAWSRegionReportEmpty(t *testing.T) {
	if got := formatAWSRegionReport(awsRegionReport{Region: "ap-south-1"}); got != "" {
		t.Errorf("formatAWSRegionReport() = %q, want empty for a region without resources", got)
	}
}

// TestFormatAWSProfileReportOmitsAccountID verifies ARNs are reduced to a
// resource type before display, so account IDs never reach the output.
func TestFormatAWSProfileReportOmitsAccountID(t *testing.T) {
	const accountID = "000000000000"
	resourceType := extractResourceTypeFromARN("arn:aws:ec2:us-east-1:" + accountID + ":instance/i-00000000000000001")

	got := formatAWSProfileReport(awsProfileReport{
		Profile:   "default",
		Connected: true,
		Regions:   []awsRegionReport{{Region: "us-east-1", Counts: map[string]int64{resourceType: 1}}},
	})
	if strings.Contains(got, accountID) {
		t.Errorf("output contains the account ID:\n%s", got)
	}
}

func TestValidateAWSRegion(t *testing.T) {
	valid := []string{
		"", // not given: every region
		"us-east-1", "eu-west-3", "ap-southeast-2", "ap-northeast-1", "sa-east-1", "me-central-1",
		"il-central-1", "mx-central-1", "ca-west-1", "af-south-1",
		// Partitions other than the commercial one.
		"us-gov-west-1", "cn-northwest-1", "us-iso-east-1", "us-isob-east-1", "eu-isoe-west-1", "eusc-de-east-1",
	}
	for _, region := range valid {
		if err := validateAWSRegion(region); err != nil {
			t.Errorf("validateAWSRegion(%q) = %v, want nil", region, err)
		}
	}

	invalid := []string{
		"us-east", "useast1", "us_east_1", "US-EAST-1", "us-east-1a", "us-east-one", "1-east-us",
		"us--east-1", "-us-east-1", "us-east-1-", " us-east-1", "us-east-1 ", "us east 1",
		"us-east-1,us-west-2", "us-east-1;id", "https://us-east-1.example.test", "all", "*", "-",
		"us-east-1.example.test/", "u-east-1", "us-east-" + strings.Repeat("1", 40),
	}
	for _, region := range invalid {
		err := validateAWSRegion(region)
		if !isUsageError(err) {
			t.Errorf("validateAWSRegion(%q) = %v, want a usage error", region, err)
			continue
		}
		if !strings.Contains(err.Error(), "invalid --region") || !strings.Contains(err.Error(), "us-east-1") {
			t.Errorf("validateAWSRegion(%q) = %q, want it to name the flag and show an example", region, err)
		}
	}
}

// The region is checked before anything else happens, so a typo can never
// reach the AWS CLI or API.
func TestCloudNativeAWSCmd_RejectsAnInvalidRegionFirst(t *testing.T) {
	previous := regionFlag
	t.Cleanup(func() { regionFlag = previous })
	regionFlag = "not-a-region"

	output := captureOutput(func() {
		if err := CloudNativeAWSCmd.RunE(CloudNativeAWSCmd, nil); !isUsageError(err) {
			t.Errorf("RunE() = %v, want a usage error", err)
		}
	})
	if output != "" {
		t.Errorf("the command printed %q before rejecting --region", output)
	}
}
