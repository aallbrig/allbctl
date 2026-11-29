package redact

import "strings"

// Account, project, subscription and tenant identifiers are not
// credentials, but they say whose cloud a pasted report came from. They are
// shown with their middle masked: enough for the owner to recognise which
// one is active, not enough for anyone else to use.

const (
	// identifierKeep is how many characters of an identifier stay readable
	// at each end.
	identifierKeep = 2
	// identifierMinLength is the shortest identifier that keeps its ends;
	// anything shorter would be mostly readable.
	identifierMinLength = 8

	// gcpServiceAccountDomain ends the address of a Google Cloud service
	// account, whose first domain label is the ID of its project.
	gcpServiceAccountDomain = ".gserviceaccount.com"

	// gkeContextPrefix starts the kubeconfig names gcloud generates:
	// gke_<project>_<location>_<cluster>.
	gkeContextPrefix = "gke_"
	gkeContextParts  = 4
)

// Identifier masks the middle of an identifier such as a project ID or a
// subscription GUID: "example-project-123456" becomes "ex********56". An
// identifier too short for that is masked entirely.
func Identifier(value string) string {
	if value == "" {
		return ""
	}
	if len(value) < identifierMinLength {
		return Mask
	}
	return value[:identifierKeep] + Mask + value[len(value)-identifierKeep:]
}

// EmailAddress masks who an e-mail address belongs to and keeps its domain:
// "dev.person@example.test" becomes "d********@example.test". The domain of
// a Google Cloud service account names its project, which is masked too. A
// value that is not an address is treated as an Identifier.
func EmailAddress(value string) string {
	local, domain, isAddress := strings.Cut(value, "@")
	if !isAddress || local == "" || domain == "" {
		return Identifier(value)
	}

	masked := Mask
	if len(local) > 1 {
		masked = local[:1] + Mask
	}
	if strings.HasSuffix(domain, gcpServiceAccountDomain) {
		if _, parent, hasParent := strings.Cut(domain, "."); hasParent {
			domain = Mask + "." + parent
		}
	}
	return masked + "@" + domain
}

// ClusterName masks the account a generated Kubernetes context or cluster
// name gives away: the AWS account ID in an EKS ARN and the project ID in a
// GKE name ("gke_<project>_<location>_<cluster>"). Names people chose
// themselves are returned unchanged.
func ClusterName(value string) string {
	value = AWSAccountIDs(value)
	if !strings.HasPrefix(value, gkeContextPrefix) {
		return value
	}
	parts := strings.SplitN(value, "_", gkeContextParts)
	if len(parts) < gkeContextParts {
		return value
	}
	parts[1] = Identifier(parts[1])
	return strings.Join(parts, "_")
}
