package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractCloudCLIVersion(t *testing.T) {
	tests := []struct {
		name     string
		cli      string
		output   string
		expected string
	}{
		{
			name:     "AWS CLI version",
			cli:      "aws",
			output:   "aws-cli/2.33.1 Python/3.13.11 Linux/6.14.0-37-generic exe/x86_64.linuxmint.22",
			expected: "2.33.1",
		},
		{
			name:     "kubectl version short",
			cli:      "kubectl",
			output:   "v1.28.0",
			expected: "1.28.0",
		},
		{
			name:     "kubectl version long",
			cli:      "kubectl",
			output:   "Client Version: v1.28.0",
			expected: "1.28.0",
		},
		{
			name:     "gcloud version",
			cli:      "gcloud",
			output:   "478.0.0",
			expected: "478.0.0",
		},
		{
			name:     "azure CLI version",
			cli:      "az",
			output:   "2.56.0",
			expected: "2.56.0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := extractCloudCLIVersion(tt.cli, tt.output)
			if result != tt.expected {
				t.Errorf("extractCloudCLIVersion(%q, %q) = %q; want %q", tt.cli, tt.output, result, tt.expected)
			}
		})
	}
}

func TestDetectCloudCLIs(t *testing.T) {
	requireHostProbes(t)
	// This test verifies the function runs without errors
	// Actual CLI detection depends on system state
	clis := detectCloudCLIs(t.Context())

	// Should return a slice (may be empty if no CLIs installed)
	if clis == nil {
		t.Error("detectCloudCLIs(t.Context()) returned nil; want non-nil slice")
	}
}

func TestGetAWSProfiles(t *testing.T) {
	requireHostProbes(t)
	// This test verifies the function runs without errors
	// Actual profiles depend on system configuration
	profiles := getAWSProfiles(t.Context())

	// Should return a slice (may be empty if no profiles configured)
	if profiles == nil {
		t.Error("getAWSProfiles() returned nil; want non-nil slice")
	}
}

func TestGetGCloudProfiles(t *testing.T) {
	requireHostProbes(t)
	// This test verifies the function runs without errors
	// Actual profiles depend on system configuration
	profiles := getGCloudProfiles(t.Context())

	// Should return a slice (may be empty if gcloud not installed)
	if profiles == nil {
		t.Error("getGCloudProfiles() returned nil; want non-nil slice")
	}
}

func TestGetAzureProfiles(t *testing.T) {
	requireHostProbes(t)
	// This test verifies the function runs without errors
	// Actual profiles depend on system configuration
	profiles := getAzureProfiles(t.Context())

	// Should return a slice (may be empty if az not installed)
	if profiles == nil {
		t.Error("getAzureProfiles() returned nil; want non-nil slice")
	}
}

func TestGetKubeContexts(t *testing.T) {
	requireHostProbes(t)
	// This test verifies the function runs without errors
	// Actual contexts depend on system configuration
	contexts := getKubeContexts(t.Context())

	// Should return a slice (may be empty if kubectl not installed)
	if contexts == nil {
		t.Error("getKubeContexts() returned nil; want non-nil slice")
	}
}

func TestGetAWSRegions(t *testing.T) {
	// This test verifies the function returns a non-empty slice
	// We can't test the actual API call without AWS credentials,
	// but we document that the function should return all AWS regions
	t.Run("returns comprehensive region list", func(t *testing.T) {
		// Function should return all known AWS regions when no specific region is configured
		// The actual test of the function would require AWS credentials
		t.Skip("getAWSRegions requires AWS credentials to test API call; fallback list is verified in implementation")
	})
}

func TestExtractResourceTypeFromARN(t *testing.T) {
	tests := []struct {
		name     string
		arn      string
		expected string
	}{
		{
			name:     "EC2 instance",
			arn:      "arn:aws:ec2:us-east-1:123456789012:instance/i-1234567890abcdef0",
			expected: "ec2::instance",
		},
		{
			name:     "S3 bucket",
			arn:      "arn:aws:s3:::my-bucket",
			expected: "s3::my-bucket",
		},
		{
			name:     "Lambda function",
			arn:      "arn:aws:lambda:us-west-2:123456789012:function/my-function",
			expected: "lambda::function",
		},
		{
			name:     "GameLift fleet",
			arn:      "arn:aws:gamelift:us-east-1:123456789012:fleet/fleet-12345678-1234-1234-1234-123456789012",
			expected: "gamelift::fleet",
		},
		{
			name:     "RDS instance",
			arn:      "arn:aws:rds:us-east-1:123456789012:db/mydb",
			expected: "rds::db",
		},
		{
			name:     "DynamoDB table",
			arn:      "arn:aws:dynamodb:us-east-1:123456789012:table/my-table",
			expected: "dynamodb::table",
		},
		{
			name:     "Invalid ARN",
			arn:      "invalid-arn",
			expected: "Unknown",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := extractResourceTypeFromARN(tt.arn)
			if result != tt.expected {
				t.Errorf("extractResourceTypeFromARN(%q) = %q; want %q", tt.arn, result, tt.expected)
			}
		})
	}
}

func TestPrintAWSDetailsWithProfiles(t *testing.T) {
	// This test documents the expected behavior with profile filtering
	// Actual test would require AWS credentials and profiles
	t.Run("filters to specific profile when --profile flag is set", func(t *testing.T) {
		t.Skip("Requires AWS credentials and multiple profiles to test profile filtering")
	})

	t.Run("processes all profiles when no --profile flag is set", func(t *testing.T) {
		t.Skip("Requires AWS credentials and multiple profiles to test profile iteration")
	})

	t.Run("shows error when specified profile does not exist", func(t *testing.T) {
		t.Skip("Requires AWS credentials to test profile validation")
	})
}

func TestParseNameList(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   []string
	}{
		{"empty", "", []string{}},
		{"blank lines only", "\n\n", []string{}},
		{"aws profiles", "default\nstaging\nproduction\n", []string{"default", "staging", "production"}},
		{"CRLF and padding", "dev@example.test\r\n  ops@example.test  \r\n", []string{"dev@example.test", "ops@example.test"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseNameList(tt.output)
			if got == nil {
				t.Fatal("parseNameList() returned nil, want an initialized slice")
			}
			assertStrings(t, got, tt.want)
		})
	}
}

func TestParseKustomizeVersion(t *testing.T) {
	tests := []struct {
		name string
		json string
		want string
	}{
		{
			name: "kubectl client version",
			json: `{"clientVersion": {"gitVersion": "v1.30.0"}, "kustomizeVersion": "v5.0.4-0.20230601165947-6ce0bf390ce3"}`,
			want: "5.0.4-0.20230601165947-6ce0bf390ce3",
		},
		{"field missing", `{"clientVersion": {"gitVersion": "v1.20.0"}}`, ""},
		{"wrong type", `{"kustomizeVersion": 5}`, ""},
		{"not JSON", "error: unknown flag", ""},
		{"empty", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseKustomizeVersion([]byte(tt.json)); got != tt.want {
				t.Errorf("parseKustomizeVersion() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExtractCloudCLIVersionEdgeCases(t *testing.T) {
	tests := []struct {
		name   string
		cli    string
		output string
		want   string
	}{
		{"empty output", "aws", "  \n", ""},
		{"aws without the usual prefix", "aws", "2.33.1", "2.33.1"},
		{"only the first line counts", "gcloud", "478.0.0\nUpdates are available\n", "478.0.0"},
		{"kubectl with kustomize line", "kubectl", "Client Version: v1.30.0\nKustomize Version: v5.0.4\n", "1.30.0"},
		{"unknown CLI returns the first line", "terraform", "Terraform v1.9.0\n", "Terraform v1.9.0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := extractCloudCLIVersion(tt.cli, tt.output); got != tt.want {
				t.Errorf("extractCloudCLIVersion(%q, %q) = %q, want %q", tt.cli, tt.output, got, tt.want)
			}
		})
	}
}

func TestFormatCloudNativeSummary(t *testing.T) {
	clis := []CloudCLIInfo{
		{Name: "aws", Version: "2.33.1", ProfileCount: 3, Connected: true},
		{Name: "gcloud", Version: "478.0.0", ProfileCount: 1, Profiles: []string{"dev@example.test"}},
		{Name: "az", ProfileCount: 0},
		{Name: "kubectl", Version: "1.30.0", KustomizeVersion: "5.0.4", ProfileCount: 1, Connected: true},
	}

	got := formatCloudNativeSummary(clis)
	want := strings.Join([]string{
		"Cloud Native:",
		"  aws (2.33.1) - 3 profiles ✓",
		"  gcloud (478.0.0) - 1 profile ✗",
		"  az - 0 profiles ✗",
		"  kubectl (1.30.0) [kustomize: 5.0.4] - 1 context ✓",
		"",
	}, "\n")
	assertText(t, got, want)

	// Account names identify a person; only their count may be shown.
	if strings.Contains(got, "example.test") {
		t.Errorf("summary leaked an account name:\n%s", got)
	}
}

func TestFormatCloudCLILinePluralisesContexts(t *testing.T) {
	tests := []struct {
		count int
		want  string
	}{
		{0, "  kubectl - 0 contexts ✗\n"},
		{1, "  kubectl - 1 context ✗\n"},
		{4, "  kubectl - 4 contexts ✗\n"},
	}

	for _, tt := range tests {
		if got := formatCloudCLILine(CloudCLIInfo{Name: "kubectl", ProfileCount: tt.count}); got != tt.want {
			t.Errorf("formatCloudCLILine(count=%d) = %q, want %q", tt.count, got, tt.want)
		}
	}
}

// TestCloudCLIsTable verifies every supported CLI is fully described, in
// the order the summary displays them.
func TestCloudCLIsTable(t *testing.T) {
	names := make([]string, 0, len(cloudCLIs))
	for _, cli := range cloudCLIs {
		names = append(names, cli.name)
		if len(cli.versionArgs) == 0 || cli.profiles == nil || cli.connected == nil {
			t.Errorf("cloud CLI %q is missing version arguments or a probe", cli.name)
		}
	}
	assertStrings(t, names, []string{"aws", "gcloud", "az", "kubectl"})
}

func TestAnyAWSProfileConnectedNoProfiles(t *testing.T) {
	if anyAWSProfileConnected(t.Context(), nil) {
		t.Error("anyAWSProfileConnected() = true with no profiles")
	}
}

// TestDetectCloudCLISkipsUninitialisedTool verifies a CLI whose state
// directory does not exist is reported without being run, so that a
// status query cannot make it create one.
func TestDetectCloudCLISkipsUninitialisedTool(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "never-created")
	t.Setenv("ALLBCTL_TEST_TOOL_HOME", missing)

	probed := false
	cli := cloudCLI{
		name:        "go", // any executable certain to be on PATH during tests
		versionArgs: []string{"version"},
		profiles: func(context.Context) []string {
			probed = true
			return []string{"dev@example.test"}
		},
		connected: func(context.Context, []string) bool {
			probed = true
			return true
		},
		home: &toolHome{envVar: "ALLBCTL_TEST_TOOL_HOME", homeDir: ".never"},
	}

	info := detectCloudCLI(t.Context(), cli)
	if info == nil {
		t.Fatal("detectCloudCLI() = nil, want the CLI reported as installed")
	}
	if probed {
		t.Error("detectCloudCLI() ran the CLI although its state directory does not exist")
	}
	if info.Version != "" || info.ProfileCount != 0 || info.Connected {
		t.Errorf("detectCloudCLI() = %+v, want an empty report", *info)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("state directory was created (stat error: %v)", err)
	}
}

func TestDetectCloudCLINotInstalled(t *testing.T) {
	if info := detectCloudCLI(t.Context(), cloudCLI{name: "allbctl-no-such-cloud-cli"}); info != nil {
		t.Errorf("detectCloudCLI() = %+v, want nil for a missing CLI", info)
	}
}

func TestKubectlConnectedWithoutContexts(t *testing.T) {
	if kubectlConnected(t.Context(), nil) {
		t.Error("kubectlConnected() = true with no contexts")
	}
}
