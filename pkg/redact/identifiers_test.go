package redact_test

import (
	"strings"
	"testing"

	"github.com/aallbrig/allbctl/pkg/redact"
)

func TestIdentifier(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{"a project ID keeps its ends", "example-project-123456", "ex" + redact.Mask + "56"},
		{"a subscription GUID keeps its ends", "00000000-1111-2222-3333-444444444444", "00" + redact.Mask + "44"},
		{"too short to keep anything", "abc1234", redact.Mask},
		{"just long enough", "abcd1234", "ab" + redact.Mask + "34"},
		{"empty stays empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := redact.Identifier(tt.value)
			if got != tt.want {
				t.Errorf("Identifier(%q) = %q, want %q", tt.value, got, tt.want)
			}
			if len(tt.value) > 4 && strings.Contains(got, tt.value[2:len(tt.value)-2]) {
				t.Errorf("Identifier(%q) = %q still holds the middle of the identifier", tt.value, got)
			}
		})
	}
}

func TestEmailAddress(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{"a person", "dev.person@example.test", "d" + redact.Mask + "@example.test"},
		{"a one-letter name", "d@example.test", redact.Mask + "@example.test"},
		{
			"a service account's domain names its project",
			"builder@example-project-123456.iam.gserviceaccount.com",
			"b" + redact.Mask + "@" + redact.Mask + ".iam.gserviceaccount.com",
		},
		{"not an address is treated as an identifier", "00000000-1111-2222-3333-444444444444", "00" + redact.Mask + "44"},
		{"empty stays empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := redact.EmailAddress(tt.value); got != tt.want {
				t.Errorf("EmailAddress(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestClusterName(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{"a local cluster is a plain name", "kind-dev", "kind-dev"},
		{
			"an EKS context is an ARN with the account ID in it",
			"arn:aws:eks:us-east-1:123456789012:cluster/staging",
			"arn:aws:eks:us-east-1:" + redact.Mask + ":cluster/staging",
		},
		{
			"a GKE context starts with the project ID",
			"gke_example-project-123456_us-central1_staging",
			"gke_ex" + redact.Mask + "56_us-central1_staging",
		},
		{"gke_ with too few parts is left alone", "gke_staging", "gke_staging"},
		{
			"an AKS admin context is the cluster name",
			"staging-admin", "staging-admin",
		},
		{"empty stays empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := redact.ClusterName(tt.value); got != tt.want {
				t.Errorf("ClusterName(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}
