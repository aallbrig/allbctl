package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/aallbrig/allbctl/pkg/outputschema"
	"github.com/aallbrig/allbctl/pkg/proc"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// Cloud CLI executables `status cloud-native` knows about.
const (
	cliAWS     = "aws"
	cliGCloud  = "gcloud"
	cliAzure   = "az"
	cliKubectl = "kubectl"

	// cliVersionSubcommand is the subcommand most CLIs print their version with.
	cliVersionSubcommand = "version"
)

var (
	regionFlag  string
	profileFlag string
)

// CloudNativeCmd represents the cloud-native command
var CloudNativeCmd = &cobra.Command{
	Use:     "cloud-native",
	Aliases: []string{"cloud_native", "cn"},
	Short:   "Display cloud CLI information and resources",
	Long: `Display cloud CLI versions and resource information for AWS, GCP, Azure, and Kubernetes.

This command shows:
- CLI version for each detected cloud provider
- Number of configured profiles/users
- Resource counts by region (when detailed subcommands are used)

Examples:
  allbctl status cloud-native          # Show summary for all detected cloud CLIs
  allbctl status cn                    # Short alias
  allbctl status cloud-native aws      # Show detailed AWS resource info
  allbctl status cn aws --region us-east-1  # AWS resources in specific region`,
	Args: noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := commandContext(cmd)
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.cloud-native")
		defer span.End()
		if jsonRequested() {
			data := gatherCloudNativeData(ctx)
			return emitJSON(cmd, outputschema.KindStatusCloudNative, &data)
		}
		summary := cloudNativeSummary(ctx)
		if summary == "" {
			// Asked for explicitly, so say so rather than print nothing.
			summary = cloudCLIsNotInstalledNotice() + "\n"
		}
		fmt.Print(summary)
		return nil
	},
}

// CloudNativeAWSCmd represents the AWS-specific command
var CloudNativeAWSCmd = &cobra.Command{
	Use:   "aws",
	Short: "Display detailed AWS resource information",
	Long: `Display detailed AWS resource information including:
- CLI version
- Configured profiles
- Resource counts by type and region (only regions with resources are shown)
- Uses AWS Resource Groups Tagging API to discover all resources

Examples:
  allbctl status cloud-native aws                           # All profiles, all regions with resources
  allbctl status cloud-native aws --region us-east-1        # All profiles, specific region
  allbctl status cloud-native aws --profile production      # Specific profile, all regions
  allbctl status cloud-native aws --profile prod --region us-east-1  # Specific profile and region`,
	Args: noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if err := validateAWSRegion(regionFlag); err != nil {
			return err
		}

		ctx := commandContext(cmd)
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.cloud-native.aws")
		defer span.End()
		query := awsQuery{Profile: profileFlag, Region: regionFlag}
		if jsonRequested() {
			data, err := gatherAWSData(ctx, query)
			if err != nil {
				return err
			}
			return emitJSON(cmd, outputschema.KindStatusCloudNativeAWS, &data)
		}
		return printAWSDetails(ctx, query)
	},
}

// localDetailNote is shared by the help of the gcp, azure and kubernetes
// views.
const localDetailNote = `
Only local configuration is read: no API or cluster is contacted, no
credential store is opened, and account, project, subscription and tenant
identifiers are shown masked. To see whether the CLI can actually reach its
service, use 'allbctl status cloud-native'.

This view has no JSON document yet, so --output json is a usage error.`

// CloudNativeGCPCmd represents the GCP-specific command
var CloudNativeGCPCmd = &cobra.Command{
	Use:   "gcp",
	Short: "Display the local gcloud configuration",
	Long: `Display what the gcloud CLI on this machine is set up to use:
- CLI version
- Configuration directory
- Active configuration, and how many there are
- Active account and project (masked), default region and zone
` + localDetailNote,
	Args: noArgs,
	RunE: localDetailView(renderGCPDetail),
}

// CloudNativeAzureCmd represents the Azure-specific command
var CloudNativeAzureCmd = &cobra.Command{
	Use:   "azure",
	Short: "Display the local Azure CLI configuration",
	Long: `Display what the Azure CLI (az) on this machine is set up to use:
- CLI version
- Configuration directory
- Default subscription, and how many there are
- Subscription ID, tenant ID and signed-in account (masked), cloud and state
` + localDetailNote,
	Args: noArgs,
	RunE: localDetailView(renderAzureDetail),
}

// CloudNativeK8sCmd represents the Kubernetes-specific command
var CloudNativeK8sCmd = &cobra.Command{
	Use:     "kubernetes",
	Aliases: []string{"k8s"},
	Short:   "Display the local kubectl configuration",
	Long: `Display what kubectl on this machine is set up to use:
- kubectl and bundled kustomize versions
- Where the kubeconfig is read from
- Current context with its cluster and namespace (generated names that embed
  an account or project ID are masked)
- Number of contexts and clusters
` + localDetailNote,
	Args: noArgs,
	RunE: localDetailView(renderKubernetesDetail),
}

func init() {
	// Add subcommands to cloud-native
	CloudNativeCmd.AddCommand(CloudNativeAWSCmd)
	CloudNativeCmd.AddCommand(CloudNativeGCPCmd)
	CloudNativeCmd.AddCommand(CloudNativeAzureCmd)
	CloudNativeCmd.AddCommand(CloudNativeK8sCmd)

	// Add flags
	CloudNativeAWSCmd.Flags().StringVar(&regionFlag, "region", "", "Specific AWS region to query")
	CloudNativeAWSCmd.Flags().StringVar(&profileFlag, "profile", "", "Specific AWS profile to query")
}

// CloudCLIInfo holds information about a cloud CLI
type CloudCLIInfo struct {
	Name             string
	Version          string
	KustomizeVersion string // For kubectl
	ProfileCount     int
	// Profiles are account names, emails or cluster contexts. They can
	// identify an account, so only their count is ever displayed.
	Profiles  []string
	Connected bool
	// Configured is false for a CLI that is installed but was never set
	// up, and was therefore not run.
	Configured bool
}

// cloudCLI says how to interrogate one cloud provider's CLI.
type cloudCLI struct {
	name string
	// versionArgs make the CLI print its version.
	versionArgs []string
	// profiles lists the configured profiles, accounts or contexts.
	profiles func(ctx context.Context) []string
	// connected reports whether the CLI can reach its backend with any of
	// the given profiles.
	connected func(ctx context.Context, profiles []string) bool
	// home, when set, is the state directory the CLI creates on first
	// use. The CLI is not run at all unless it already exists, so that a
	// status query never initialises a tool the user has not set up.
	home *toolHome
}

// cloudCLIs lists the supported CLIs in the order they are displayed.
var cloudCLIs = []cloudCLI{
	{
		name:        cliAWS,
		versionArgs: []string{cliVersionFlag},
		profiles:    getAWSProfiles,
		connected:   anyAWSProfileConnected,
	},
	{
		name:        cliGCloud,
		versionArgs: []string{cliVersionSubcommand, "--format", "value(version)"},
		profiles:    getGCloudProfiles,
		connected:   func(ctx context.Context, _ []string) bool { return checkGCloudConnectivity(ctx) },
		home:        &gcloudHome,
	},
	{
		name:        cliAzure,
		versionArgs: []string{cliVersionSubcommand, "--query", "\"azure-cli\"", "-o", "tsv"},
		profiles:    getAzureProfiles,
		connected:   func(ctx context.Context, _ []string) bool { return checkAzureConnectivity(ctx) },
		home:        &azureHome,
	},
	{
		name:        cliKubectl,
		versionArgs: []string{cliVersionSubcommand, "--client"},
		profiles:    getKubeContexts,
		connected:   kubectlConnected,
	},
}

// cloudCLIsNotInstalledNotice says that none of the supported cloud CLIs is
// installed, naming them.
func cloudCLIsNotInstalledNotice() string {
	names := make([]string, 0, len(cloudCLIs))
	for _, cli := range cloudCLIs {
		names = append(names, cli.name)
	}
	return notInstalledNotice(fmt.Sprintf("cloud CLIs (%s)", strings.Join(names, ", ")))
}

// anyAWSProfileConnected reports whether at least one of the AWS profiles
// has working credentials. Profiles are checked concurrently, at most
// statusProbeWorkers at a time.
func anyAWSProfileConnected(ctx context.Context, profiles []string) bool {
	return slices.Contains(mapConcurrently(ctx, statusProbeWorkers, profiles, checkAWSProfileConnectivity), true)
}

// checkAWSProfileConnectivity checks if a specific AWS profile can connect:
// whether AWS accepts its credentials. The answer is remembered for
// awsIdentityTTL, or until the profile's configuration or cached sessions
// change (see connected).
func checkAWSProfileConnectivity(ctx context.Context, profile string) bool {
	return connected(ctx, connectivityCheck{
		Kind:  answerKindAWSIdentity,
		Name:  profile,
		Bin:   cliAWS,
		Args:  []string{"sts", "get-caller-identity", "--profile", profile},
		State: localAWSFiles().credentialState(),
		TTL:   awsIdentityTTL,
	})
}

// checkGCloudConnectivity checks if gcloud CLI can connect to GCP
func checkGCloudConnectivity(ctx context.Context) bool {
	account, err := proc.OutputString(ctx, cliGCloud, "auth", "list", "--filter=status:ACTIVE", "--format=value(account)")
	return err == nil && account != ""
}

// checkAzureConnectivity checks if Azure CLI can connect to Azure
func checkAzureConnectivity(ctx context.Context) bool {
	return proc.Run(ctx, cliAzure, "account", "show") == nil
}

// kubectlConnected reports whether kubectl can reach a cluster. Asking
// makes kubectl write its discovery cache under ~/.kube, so the probe is
// skipped when there is no context to reach or no ~/.kube to cache in
// (a kubeconfig supplied only through $KUBECONFIG, for example).
func kubectlConnected(ctx context.Context, contexts []string) bool {
	return len(contexts) > 0 && kubeHome.exists() && checkKubectlConnectivity(ctx)
}

// checkKubectlConnectivity checks if kubectl can connect to a cluster. The
// answer is remembered for clusterReachableTTL, or until the kubeconfig
// changes.
func checkKubectlConnectivity(ctx context.Context) bool {
	return connected(ctx, connectivityCheck{
		Kind:  answerKindClusterReachable,
		Name:  cliKubectl,
		Bin:   cliKubectl,
		Args:  []string{"cluster-info"},
		State: kubeConfigState(userHomeDir(), os.Getenv),
		TTL:   clusterReachableTTL,
	})
}

// getKustomizeVersion gets the kustomize version from kubectl
func getKustomizeVersion(ctx context.Context) string {
	output, err := cachedVersionStdout(ctx, cliKubectl, cliVersionSubcommand, "--client", "-o", "json")
	if err != nil {
		return ""
	}
	return parseKustomizeVersion(output)
}

// parseKustomizeVersion reads the top-level kustomizeVersion field of
// `kubectl version --client -o json`, without its "v" prefix.
func parseKustomizeVersion(versionJSON []byte) string {
	var result struct {
		KustomizeVersion string `json:"kustomizeVersion"`
	}
	if err := json.Unmarshal(versionJSON, &result); err != nil {
		return ""
	}
	return strings.TrimPrefix(result.KustomizeVersion, "v")
}

// detectCloudCLIs detects installed cloud CLIs and their info. The CLIs
// are interrogated concurrently and returned in display order.
func detectCloudCLIs(ctx context.Context) []CloudCLIInfo {
	results := make([]*CloudCLIInfo, len(cloudCLIs))
	var wg sync.WaitGroup
	for i, cli := range cloudCLIs {
		wg.Go(func() {
			results[i] = detectCloudCLI(ctx, cli)
		})
	}
	wg.Wait()

	clis := []CloudCLIInfo{}
	for _, info := range results {
		if info != nil {
			clis = append(clis, *info)
		}
	}
	return clis
}

// detectCloudCLI gathers the summary for one CLI, or nil when it is not
// installed.
func detectCloudCLI(ctx context.Context, cli cloudCLI) *CloudCLIInfo {
	if !proc.Exists(cli.name) {
		return nil
	}

	if cli.home != nil && !cli.home.exists() {
		// Installed but never set up: report it without running it.
		return &CloudCLIInfo{Name: cli.name, Profiles: []string{}}
	}

	profiles := cli.profiles(ctx)
	info := &CloudCLIInfo{
		Name:         cli.name,
		ProfileCount: len(profiles),
		Profiles:     profiles,
		Configured:   true,
	}

	// The versions and the connectivity check do not depend on each other.
	var wg sync.WaitGroup
	wg.Go(func() { info.Version = getCloudCLIVersion(ctx, cli.name) })
	if cli.name == cliKubectl {
		wg.Go(func() { info.KustomizeVersion = getKustomizeVersion(ctx) })
	}
	info.Connected = cli.connected(ctx, profiles)
	wg.Wait()
	return info
}

// getCloudCLIVersion gets the version of a cloud CLI
func getCloudCLIVersion(ctx context.Context, name string) string {
	for _, cli := range cloudCLIs {
		if cli.name != name {
			continue
		}
		output, err := cachedVersionOutput(ctx, cli.name, cli.versionArgs...)
		if err != nil {
			return ""
		}
		return extractCloudCLIVersion(name, string(output))
	}
	return ""
}

// extractCloudCLIVersion extracts clean version from cloud CLI output
func extractCloudCLIVersion(cli, output string) string {
	output = strings.TrimSpace(output)
	if output == "" {
		return ""
	}

	firstLine, _, _ := strings.Cut(output, "\n")
	firstLine = strings.TrimSpace(firstLine)

	switch cli {
	case cliAWS:
		// "aws-cli/2.33.1 Python/3.13.11 Linux/6.14.0-37-generic exe/x86_64.linuxmint.22"
		if strings.HasPrefix(firstLine, "aws-cli/") {
			return strings.TrimPrefix(strings.Fields(firstLine)[0], "aws-cli/")
		}
	case cliKubectl:
		return extractKubectlVersion(firstLine)
	}

	// gcloud and az are asked for the bare version number.
	return firstLine
}

// extractKubectlVersion handles "Client Version: v1.28.0" and "v1.28.0".
func extractKubectlVersion(firstLine string) string {
	if strings.Contains(firstLine, "Client Version:") {
		for part := range strings.FieldsSeq(firstLine) {
			if after, ok := strings.CutPrefix(part, "v"); ok {
				return after
			}
		}
	}
	return strings.TrimPrefix(firstLine, "v")
}

// parseNameList splits one-name-per-line CLI output into its non-blank,
// trimmed names. It never returns nil.
func parseNameList(output string) []string {
	names := []string{}
	for line := range strings.SplitSeq(output, "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// listNames runs a CLI command that prints one name per line. A failing
// command yields an empty list.
func listNames(ctx context.Context, name string, args ...string) []string {
	output, err := proc.OutputString(ctx, name, args...)
	if err != nil {
		return []string{}
	}
	return parseNameList(output)
}

// getAWSProfiles returns list of AWS profiles. They are read from the
// shared configuration and credentials files, which is what `aws configure
// list-profiles` does after a second of start-up.
func getAWSProfiles(context.Context) []string {
	return readAWSProfiles(localAWSFiles())
}

// getGCloudProfiles returns list of GCP accounts
func getGCloudProfiles(ctx context.Context) []string {
	return listNames(ctx, cliGCloud, "auth", "list", "--format", "value(account)")
}

// getAzureProfiles returns list of Azure accounts
func getAzureProfiles(ctx context.Context) []string {
	return listNames(ctx, cliAzure, "account", "list", "--query", "[].user.name", "-o", "tsv")
}

// getKubeContexts returns one entry per kubectl context. Only how many
// there are is displayed, and only that is remembered (see
// kubeContextCount): a context's name can identify an account, so the
// entries are blank.
func getKubeContexts(ctx context.Context) []string {
	return make([]string, kubeContextCount(ctx))
}

// cloudNativeSummary gathers the installed cloud CLIs, records what was
// found and returns the "Cloud Native:" block (see formatCloudNativeSummary)
// shown by both `status cloud-native` and `status`.
func cloudNativeSummary(ctx context.Context) string {
	clis := detectCloudCLIs(ctx)

	cliNames := make([]string, 0, len(clis))
	for _, cli := range clis {
		cliNames = append(cliNames, cli.Name)
	}
	telemetry.Logger.InfoContext(ctx, "status.cloud-native", "cli_count", len(clis), "clis", cliNames)
	trace.SpanFromContext(ctx).SetAttributes(
		attribute.Int("cloud_native.cli_count", len(clis)),
		attribute.StringSlice("cloud_native.clis", cliNames),
	)
	return formatCloudNativeSummary(clis)
}

// formatCloudNativeSummary renders the "Cloud Native:" section: one line
// per CLI with its version, profile count and connectivity mark. It is
// empty when no cloud CLI is installed.
func formatCloudNativeSummary(clis []CloudCLIInfo) string {
	if len(clis) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Cloud Native:\n")
	for _, cli := range clis {
		b.WriteString(formatCloudCLILine(cli))
	}
	return b.String()
}

func formatCloudCLILine(cli CloudCLIInfo) string {
	line := "  " + cli.Name
	if cli.Version != "" {
		line += fmt.Sprintf(" (%s)", cli.Version)
	}

	// kubectl bundles kustomize and calls its profiles "contexts".
	noun := "profile"
	if cli.Name == cliKubectl {
		noun = "context"
		if cli.KustomizeVersion != "" {
			line += fmt.Sprintf(" [kustomize: %s]", cli.KustomizeVersion)
		}
	}
	line += " - " + quantity(cli.ProfileCount, noun)

	if cli.Connected {
		return line + " ✓\n"
	}
	return line + " ✗\n"
}
