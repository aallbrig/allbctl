package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// The "Cloud Native" lines of `allbctl status` say, per CLI, how many
// profiles are configured and whether any of them can reach the cloud. The
// second question is a network call made with the user's credentials (one
// `aws sts get-caller-identity` per profile, `kubectl cluster-info`), which
// a status summary should not repeat on every run. So only whether the call
// succeeded is remembered: nothing of what the cloud answered (account,
// user or role identifiers) is read, let alone written to the cache.
const (
	// awsIdentityTTL is how long "this profile's credentials work" is
	// served from the cache.
	awsIdentityTTL = time.Hour
	// clusterReachableTTL is how long "kubectl reaches a cluster" is
	// served from the cache.
	clusterReachableTTL = 10 * time.Minute
	// notConnectedTTL is how long a failed connectivity check is
	// remembered. Signing in changes the files the check is fingerprinted
	// by, which asks again at once.
	notConnectedTTL = 10 * time.Minute
	// connectivityTimeout bounds one connectivity check: without a network
	// the summary must not wait for it.
	connectivityTimeout = 5 * time.Second

	// kubeContextsTTL is how long the number of kubectl contexts is served
	// from the cache while the kubeconfig is unchanged.
	kubeContextsTTL = 6 * time.Hour

	answerKindAWSIdentity      = "aws-identity"
	answerKindClusterReachable = "cluster-reachable"
	answerKindKubeContexts     = "kube-contexts"
)

// errNotConnected is the remembered failure of a connectivity check.
var errNotConnected = errors.New("not connected")

// awsFiles locates the AWS CLI's configuration, which may be moved with
// environment variables.
type awsFiles struct {
	home   string
	getenv func(string) string
}

// localAWSFiles locates the configuration of the current user.
func localAWSFiles() awsFiles {
	return awsFiles{home: userHomeDir(), getenv: os.Getenv}
}

func (f awsFiles) dir() string {
	return filepath.Join(f.home, ".aws")
}

// config is the shared configuration file (~/.aws/config).
func (f awsFiles) config() string {
	if path := f.getenv("AWS_CONFIG_FILE"); path != "" {
		return path
	}
	return filepath.Join(f.dir(), "config")
}

// credentials is the shared credentials file (~/.aws/credentials).
func (f awsFiles) credentials() string {
	if path := f.getenv("AWS_SHARED_CREDENTIALS_FILE"); path != "" {
		return path
	}
	return filepath.Join(f.dir(), "credentials")
}

// credentialState fingerprints everything that decides whether a profile's
// credentials work, short of asking AWS: the configuration, the cached
// single sign-on sessions (signing in rewrites them), and whether
// credentials are supplied through the environment. Only the presence of
// those variables is recorded, never their value. The CLI's cache of
// assumed-role credentials (~/.aws/cli/cache) is left out: the check itself
// writes to it.
func (f awsFiles) credentialState() string {
	state := []string{fileState(
		f.config(), f.credentials(),
		filepath.Join(f.dir(), "sso", "cache"),
		filepath.Join(f.dir(), "login", "cache"),
	)}
	for _, name := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_WEB_IDENTITY_TOKEN_FILE"} {
		if f.getenv(name) != "" {
			state = append(state, name)
		}
	}
	return strings.Join(state, "|")
}

// Section names of the AWS configuration files.
const (
	awsProfileSectionPrefix = "profile"
)

// iniSections returns the section names of an INI file, in order, without
// the brackets.
func iniSections(content string) []string {
	var sections []string
	for line := range strings.SplitSeq(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "[") {
			continue
		}
		if end := strings.Index(line, "]"); end > 0 {
			sections = append(sections, line[1:end])
		}
	}
	return sections
}

// awsProfileNames lists the profiles defined in the shared configuration
// file and the shared credentials file, as `aws configure list-profiles`
// does: the configuration's "[default]" and "[profile <name>]" sections in
// file order, then the credentials file's sections that were not named yet.
// Other sections of the configuration ("[sso-session ...]", "[services
// ...]") are not profiles. It never returns nil.
func awsProfileNames(config, credentials string) []string {
	names := []string{}
	seen := make(map[string]bool)
	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}

	for _, section := range iniSections(config) {
		if section == awsDefaultProfile {
			add(section)
			continue
		}
		// "profile dev", or "profile "two words"".
		if fields := strings.Fields(section); len(fields) >= 2 && fields[0] == awsProfileSectionPrefix {
			add(strings.Trim(strings.TrimSpace(strings.TrimPrefix(section, awsProfileSectionPrefix)), `"'`))
		}
	}
	for _, section := range iniSections(credentials) {
		add(strings.TrimSpace(section))
	}
	return names
}

// readAWSProfiles reads the profile names from the files at files. A file
// that is missing or unreadable defines no profiles.
func readAWSProfiles(files awsFiles) []string {
	read := func(path string) string {
		content, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			return ""
		}
		return string(content)
	}
	return awsProfileNames(read(files.config()), read(files.credentials()))
}

// connectivityCheck is one "can this CLI reach its cloud" question.
type connectivityCheck struct {
	// Kind and Name identify the question in the cache. The name is only
	// used to derive the cache file's name; it is not written to it.
	Kind string
	Name string
	// Bin is the CLI and Args the command that succeeds when connected.
	Bin  string
	Args []string
	// State fingerprints the credentials the answer depends on.
	State string
	// TTL is how long "connected" is served from the cache.
	TTL time.Duration
}

// connected answers check from the cache or by running its command, which
// gets connectivityTimeout to answer. Only whether it succeeded is kept.
func connected(ctx context.Context, check connectivityCheck) bool {
	question := toolQuestion{
		Kind:       check.Kind,
		Name:       check.Name,
		Bin:        check.Bin,
		State:      check.State,
		TTL:        check.TTL,
		FailureTTL: notConnectedTTL,
	}
	reachable, err := cachedToolAnswer(ctx, question, func(ctx context.Context) (bool, error) {
		ctx, cancel := context.WithTimeout(ctx, connectivityTimeout)
		defer cancel()
		if err := proc.Run(ctx, check.Bin, check.Args...); err != nil {
			return false, errNotConnected
		}
		return true, nil
	})
	return err == nil && reachable
}

// cachedVersionStdout is cachedVersionOutput without the command's standard
// error, like proc.Output.
func cachedVersionStdout(ctx context.Context, name string, args ...string) ([]byte, error) {
	return cachedCommandOutput(ctx, probeStdout, name, args)
}

// kubeConfigState fingerprints the kubeconfig files kubectl merges:
// $KUBECONFIG's, or ~/.kube/config. Switching context rewrites one of them.
func kubeConfigState(home string, getenv func(string) string) string {
	paths := filepath.SplitList(getenv("KUBECONFIG"))
	if len(paths) == 0 {
		paths = []string{filepath.Join(home, ".kube", "config")}
	}
	return fileState(paths...)
}

// kubeContextCount is the number of contexts in the kubeconfig, as
// `kubectl config get-contexts` lists them. kubectl only reads the
// kubeconfig files for that, so the count is remembered until one of them
// changes, for kubeContextsTTL at most.
func kubeContextCount(ctx context.Context) int {
	question := toolQuestion{
		Kind:       answerKindKubeContexts,
		Name:       cliKubectl,
		Bin:        cliKubectl,
		State:      kubeConfigState(userHomeDir(), os.Getenv),
		TTL:        kubeContextsTTL,
		FailureTTL: notConnectedTTL,
	}
	count, err := cachedToolAnswer(ctx, question, func(ctx context.Context) (int, error) {
		output, err := proc.OutputString(ctx, cliKubectl, "config", "get-contexts", "-o", "name")
		if err != nil {
			return 0, err
		}
		return len(parseNameList(output)), nil
	})
	if err != nil {
		return 0
	}
	return count
}
