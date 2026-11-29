package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aallbrig/allbctl/pkg/proc"
	"github.com/aallbrig/allbctl/pkg/redact"
)

// The gcp, azure and kubernetes views of `status cloud-native` report what
// the CLI on this machine is set up to talk to: its version, where its
// configuration lives and which account, project, subscription or context
// is active. They read configuration only. Nothing is asked of a cloud API
// or a cluster, no credential store is opened, and whatever identifies an
// account is masked (see pkg/redact).

const (
	// cloudDetailLabelWidth aligns the values of a detail view.
	cloudDetailLabelWidth = 18

	cloudDetailNone = "none"

	// gcloudDefaultConfiguration is the configuration gcloud uses until
	// another one is activated.
	gcloudDefaultConfiguration = "default"
	gcloudActiveConfigEnv      = "CLOUDSDK_ACTIVE_CONFIG_NAME"
	gcloudActiveConfigFile     = "active_config"
	gcloudConfigurationsDir    = "configurations"
	gcloudConfigurationPrefix  = "config_"

	azureProfileFile = "azureProfile.json"

	kubeconfigEnv = "KUBECONFIG"
)

// cloudDetailHost is the host access the detail views need. Tests answer
// with fixed samples.
type cloudDetailHost struct {
	installed func(bin string) bool
	// version returns the version of an installed cloud CLI, or "".
	version func(ctx context.Context, cli string) string
	// configDir returns the state directory a tool already has, or "".
	configDir func(home toolHome) string
	// readFile returns a file's content, or nil when it cannot be read.
	readFile func(path string) []byte
	// fileExists reports whether path is an existing file.
	fileExists func(path string) bool
	// fileNames lists the entries of a directory; none when it is missing.
	fileNames func(dir string) []string
	getenv    func(key string) string
	// userHome is the user's home directory, or "" when unknown.
	userHome string
	// kubeConfigView returns `kubectl config view -o json`, or nil.
	kubeConfigView func(ctx context.Context) []byte
	// kustomizeVersion returns the kustomize bundled with kubectl, or "".
	kustomizeVersion func(ctx context.Context) string
}

// localCloudDetailHost reads this machine.
func localCloudDetailHost() cloudDetailHost {
	return cloudDetailHost{
		installed: proc.Exists,
		version:   getCloudCLIVersion,
		configDir: existingToolHome,
		readFile: func(path string) []byte {
			content, err := os.ReadFile(filepath.Clean(path))
			if err != nil {
				return nil
			}
			return content
		},
		fileExists: func(path string) bool {
			stat, err := os.Stat(path)
			return err == nil && !stat.IsDir()
		},
		fileNames: func(dir string) []string {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return nil
			}
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			return names
		},
		getenv:   os.Getenv,
		userHome: userHomeDir(),
		kubeConfigView: func(ctx context.Context) []byte {
			// Prints the merged kubeconfig; it does not contact a cluster.
			out, err := proc.Output(ctx, cliKubectl, "config", "view", "-o", "json")
			if err != nil {
				return nil
			}
			return out
		},
		kustomizeVersion: getKustomizeVersion,
	}
}

// existingToolHome returns the first of the tool's state directories that
// exists, or "".
func existingToolHome(home toolHome) string {
	for _, dir := range home.candidates(hostGOOS, os.Getenv) {
		if stat, err := os.Stat(dir); err == nil && stat.IsDir() {
			return dir
		}
	}
	return ""
}

// localDetailView is the body of a cloud subcommand that reports local
// configuration. Its report has no JSON document yet, so --output json is a
// usage error rather than a document that says nothing.
func localDetailView(render func(ctx context.Context, host cloudDetailHost) string) func(cmd *cobra.Command, _ []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		if jsonRequested() {
			return errNoJSONOutput(cmd)
		}
		fmt.Print(render(commandContext(cmd), localCloudDetailHost()))
		return nil
	}
}

// cloudDetail builds the text of one detail view.
type cloudDetail struct {
	text strings.Builder
}

// heading writes "Title (cli 1.2.3[, extra])".
func (d *cloudDetail) heading(title, cli, version string, extras ...string) {
	parts := []string{cli}
	if version != "" {
		parts[0] = cli + " " + version
	}
	for _, extra := range extras {
		if extra != "" {
			parts = append(parts, extra)
		}
	}
	fmt.Fprintf(&d.text, "%s (%s)\n", title, strings.Join(parts, ", "))
}

// line writes one aligned "label: value" row; a row without a value is
// left out.
func (d *cloudDetail) line(label, value string) {
	if value == "" {
		return
	}
	fmt.Fprintf(&d.text, "  %-*s %s\n", cloudDetailLabelWidth, label+":", value)
}

// footer says where the report came from, so nobody takes it for the state
// of the cloud account itself.
func (d *cloudDetail) footer(source string) string {
	fmt.Fprintf(&d.text, "  Read from %s only; nothing was asked of the service.\n", source)
	return d.text.String()
}

// abbreviateHome writes a path under the home directory with "~".
func abbreviateHome(path, home string) string {
	if home == "" {
		return path
	}
	if rest, under := strings.CutPrefix(path, home); under && (rest == "" || strings.ContainsAny(rest[:1], `/\`)) {
		return "~" + rest
	}
	return path
}

// oneOf renders "name (1 of 3 things)", or just the name when it is the
// only one.
func oneOf(name string, total int, thing string) string {
	if total <= 1 {
		return name
	}
	return fmt.Sprintf("%s (1 of %s)", name, quantity(total, thing))
}

// notConfiguredNotice says that a CLI is installed but has never been set
// up, which is why it was not run.
func notConfiguredNotice(cli, hint string) string {
	return fmt.Sprintf("%s: installed, not configured (%s)\n", cli, hint)
}

// gcloudConfiguration is the active gcloud configuration.
type gcloudConfiguration struct {
	Name string
	// Count is how many configurations exist.
	Count   int
	Account string
	Project string
	Region  string
	Zone    string
}

// readGCloudConfiguration reads the active configuration from gcloud's
// configuration directory: the name in active_config (or the environment),
// the properties in configurations/config_<name>.
func readGCloudConfiguration(host cloudDetailHost, dir string) gcloudConfiguration {
	config := gcloudConfiguration{Name: gcloudDefaultConfiguration}
	if name := strings.TrimSpace(string(host.readFile(filepath.Join(dir, gcloudActiveConfigFile)))); name != "" {
		config.Name = name
	}
	if name := host.getenv(gcloudActiveConfigEnv); name != "" {
		config.Name = name
	}

	configurations := filepath.Join(dir, gcloudConfigurationsDir)
	for _, file := range host.fileNames(configurations) {
		if strings.HasPrefix(file, gcloudConfigurationPrefix) {
			config.Count++
		}
	}

	properties := parseINI(string(host.readFile(filepath.Join(configurations, gcloudConfigurationPrefix+config.Name))))
	config.Account = properties["core"]["account"]
	config.Project = properties["core"]["project"]
	config.Region = properties["compute"]["region"]
	config.Zone = properties["compute"]["zone"]
	return config
}

// parseINI reads "[section]" headers and "key = value" lines.
func parseINI(content string) map[string]map[string]string {
	sections := map[string]map[string]string{}
	section := ""
	for line := range strings.SplitSeq(content, "\n") {
		line = strings.TrimSpace(line)
		if name, isHeader := strings.CutPrefix(line, "["); isHeader {
			section = strings.TrimSuffix(name, "]")
			continue
		}
		key, value, isProperty := strings.Cut(line, "=")
		if !isProperty || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if sections[section] == nil {
			sections[section] = map[string]string{}
		}
		sections[section][strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return sections
}

// renderGCPDetail is `status cloud-native gcp`.
func renderGCPDetail(ctx context.Context, host cloudDetailHost) string {
	if !host.installed(cliGCloud) {
		return notInstalledNotice(cliGCloud) + "\n"
	}
	dir := host.configDir(gcloudHome)
	if dir == "" {
		// gcloud creates its configuration directory when first run, so it
		// is not even asked for its version.
		return notConfiguredNotice(cliGCloud, "no configuration directory; run 'gcloud init'")
	}

	config := readGCloudConfiguration(host, dir)
	var detail cloudDetail
	detail.heading("GCP", cliGCloud, host.version(ctx, cliGCloud))
	detail.line("Config directory", abbreviateHome(dir, host.userHome))
	detail.line("Configuration", oneOf(config.Name, config.Count, "configuration"))
	detail.line("Account", firstNonEmpty(redact.EmailAddress(config.Account), cloudDetailNone+" (run 'gcloud auth login')"))
	detail.line("Project", firstNonEmpty(redact.Identifier(config.Project), cloudDetailNone+" (run 'gcloud config set project')"))
	detail.line("Region", config.Region)
	detail.line("Zone", config.Zone)
	return detail.footer("the local gcloud configuration")
}

// azureProfile is ~/.azure/azureProfile.json: the subscriptions `az login`
// found. It holds no tokens; those are in a separate cache that is never
// opened here.
type azureProfile struct {
	Subscriptions []azureSubscription `json:"subscriptions"`
}

type azureSubscription struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	State           string `json:"state"`
	IsDefault       bool   `json:"isDefault"`
	TenantID        string `json:"tenantId"`
	EnvironmentName string `json:"environmentName"`
	User            struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"user"`
}

// parseAzureProfile decodes azureProfile.json, which az writes with a
// UTF-8 byte order mark.
func parseAzureProfile(content []byte) azureProfile {
	var profile azureProfile
	if err := json.Unmarshal(bytes.TrimPrefix(bytes.TrimSpace(content), []byte(utf8BOM)), &profile); err != nil {
		return azureProfile{}
	}
	return profile
}

// active returns the default subscription, or the first when none is
// marked, and whether there is one at all.
func (p azureProfile) active() (azureSubscription, bool) {
	for _, subscription := range p.Subscriptions {
		if subscription.IsDefault {
			return subscription, true
		}
	}
	if len(p.Subscriptions) > 0 {
		return p.Subscriptions[0], true
	}
	return azureSubscription{}, false
}

// renderAzureDetail is `status cloud-native azure`.
func renderAzureDetail(ctx context.Context, host cloudDetailHost) string {
	if !host.installed(cliAzure) {
		return notInstalledNotice(cliAzure) + "\n"
	}
	dir := host.configDir(azureHome)
	if dir == "" {
		return notConfiguredNotice(cliAzure, "no configuration directory; run 'az login'")
	}

	profile := parseAzureProfile(host.readFile(filepath.Join(dir, azureProfileFile)))
	var detail cloudDetail
	detail.heading("Azure", cliAzure, host.version(ctx, cliAzure))
	detail.line("Config directory", abbreviateHome(dir, host.userHome))

	subscription, signedIn := profile.active()
	if !signedIn {
		detail.line("Subscription", cloudDetailNone+" (run 'az login')")
		return detail.footer("the local az configuration")
	}

	account := redact.EmailAddress(subscription.User.Name)
	if account != "" && subscription.User.Type != "" {
		account += " (" + subscription.User.Type + ")"
	}
	// A subscription's display name can embed an account or subscription ID.
	name := redact.AWSAccountIDs(firstNonEmpty(subscription.Name, "unnamed"))
	detail.line("Subscription", oneOf(name, len(profile.Subscriptions), "subscription"))
	detail.line("Subscription ID", redact.Identifier(subscription.ID))
	detail.line("Tenant ID", redact.Identifier(subscription.TenantID))
	detail.line("Account", account)
	detail.line("Cloud", subscription.EnvironmentName)
	detail.line("State", subscription.State)
	return detail.footer("the local az configuration")
}

// kubeConfig is the part of `kubectl config view -o json` that names
// things. Users, their tokens and certificates, and the clusters' server
// addresses are deliberately not decoded.
type kubeConfig struct {
	CurrentContext string `json:"current-context"`
	Contexts       []struct {
		Name    string `json:"name"`
		Context struct {
			Cluster   string `json:"cluster"`
			Namespace string `json:"namespace"`
		} `json:"context"`
	} `json:"contexts"`
	Clusters []struct {
		Name string `json:"name"`
	} `json:"clusters"`
}

func parseKubeConfig(content []byte) kubeConfig {
	var config kubeConfig
	if err := json.Unmarshal(content, &config); err != nil {
		return kubeConfig{}
	}
	return config
}

// kubeconfigSource describes where kubectl reads its configuration from
// and reports whether any of it exists.
func kubeconfigSource(host cloudDetailHost) (description string, present bool) {
	if list := host.getenv(kubeconfigEnv); list != "" {
		paths := filepath.SplitList(list)
		found := 0
		for _, path := range paths {
			if host.fileExists(path) {
				found++
			}
		}
		return fmt.Sprintf("$%s (%d of %s present)", kubeconfigEnv, found, quantity(len(paths), "file")), found > 0
	}

	if host.userHome == "" {
		return cloudDetailNone, false
	}
	path := filepath.Join(host.userHome, ".kube", "config")
	if !host.fileExists(path) {
		return cloudDetailNone + " (" + abbreviateHome(path, host.userHome) + " does not exist)", false
	}
	return abbreviateHome(path, host.userHome), true
}

// renderKubernetesDetail is `status cloud-native kubernetes`.
func renderKubernetesDetail(ctx context.Context, host cloudDetailHost) string {
	if !host.installed(cliKubectl) {
		return notInstalledNotice(cliKubectl) + "\n"
	}

	kustomize := host.kustomizeVersion(ctx)
	if kustomize != "" {
		kustomize = "kustomize " + kustomize
	}
	var detail cloudDetail
	detail.heading("Kubernetes", cliKubectl, host.version(ctx, cliKubectl), kustomize)

	source, present := kubeconfigSource(host)
	detail.line("Kubeconfig", source)
	if !present {
		detail.line("Current context", cloudDetailNone)
		return detail.footer("the local kubeconfig")
	}

	config := parseKubeConfig(host.kubeConfigView(ctx))
	if config.CurrentContext == "" {
		detail.line("Current context", cloudDetailNone+" (run 'kubectl config use-context')")
	} else {
		detail.line("Current context", oneOf(redact.ClusterName(config.CurrentContext), len(config.Contexts), "context"))
	}
	for _, entry := range config.Contexts {
		if entry.Name != config.CurrentContext {
			continue
		}
		detail.line("Cluster", redact.ClusterName(entry.Context.Cluster))
		detail.line("Namespace", firstNonEmpty(entry.Context.Namespace, "default"))
	}
	detail.line("Contexts", strconv.Itoa(len(config.Contexts)))
	detail.line("Clusters", strconv.Itoa(len(config.Clusters)))
	return detail.footer("the local kubeconfig")
}
