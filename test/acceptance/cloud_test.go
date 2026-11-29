//go:build acceptance

package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Identifiers written into the throwaway cloud configuration. None of them
// may be printed in full.
const (
	fakeCloudAccount      = "dev.person@example.test"
	fakeCloudProject      = "example-project-123456"
	fakeCloudSubscription = "00000000-1111-2222-3333-444444444444"
	fakeCloudTenant       = "99999999-8888-7777-6666-555555555555"
	fakeAWSAccountID      = "123456789012"
)

// What the fake cloud CLIs print.
const (
	fakeGCloudVersionOutput  = "502.0.0\n"
	fakeAzureVersionOutput   = "2.60.0\n"
	fakeKubectlVersionOutput = "Client Version: v1.30.0\nKustomize Version: v5.0.4\n"
	fakeKubectlVersionJSON   = `{"clientVersion":{"gitVersion":"v1.30.0"},"kustomizeVersion":"v5.0.4"}` + "\n"
	fakeKubectlConfigView    = `{"kind":"Config","apiVersion":"v1",` +
		`"clusters":[{"name":"arn:aws:eks:us-east-1:` + fakeAWSAccountID + `:cluster/staging",` +
		`"cluster":{"server":"https://EXAMPLE.gr7.us-east-1.eks.amazonaws.com"}}],` +
		`"users":[{"name":"staging","user":{"token":"` + sentinelSecret + `"}}],` +
		`"contexts":[{"name":"arn:aws:eks:us-east-1:` + fakeAWSAccountID + `:cluster/staging",` +
		`"context":{"cluster":"arn:aws:eks:us-east-1:` + fakeAWSAccountID + `:cluster/staging","user":"staging","namespace":"payments"}}],` +
		`"current-context":"arn:aws:eks:us-east-1:` + fakeAWSAccountID + `:cluster/staging"}` + "\n"
)

// fakeKubectlOutput answers the kubectl invocations the detail view makes.
func fakeKubectlOutput(args []string) string {
	joined := strings.Join(args, " ")
	switch {
	case strings.HasPrefix(joined, "config view"):
		return fakeKubectlConfigView
	case strings.Contains(joined, "-o json"):
		return fakeKubectlVersionJSON
	default:
		return fakeKubectlVersionOutput
	}
}

// writeFiles creates the given files (paths relative to root, with forward
// slashes).
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// cloudHome returns a throwaway HOME holding gcloud, az and kubectl
// configuration next to credential files that hold the sentinel secret,
// the environment that points allbctl at it and at fake CLIs, and the file
// the fakes log their command lines to.
func cloudHome(t *testing.T) (home string, env []string, logFile string) {
	t.Helper()

	home = throwawayHome(t)
	writeFiles(t, home, map[string]string{
		".config/gcloud/active_config":                 "work\n",
		".config/gcloud/configurations/config_default": "[core]\naccount = other@example.test\n",
		".config/gcloud/configurations/config_work": "[core]\naccount = " + fakeCloudAccount + "\nproject = " + fakeCloudProject +
			"\n[compute]\nregion = us-central1\n",
		".config/gcloud/credentials.db":                       sentinelSecret,
		".config/gcloud/application_default_credentials.json": `{"refresh_token":"` + sentinelSecret + `"}`,

		".azure/azureProfile.json": "\xef\xbb\xbf" + `{"subscriptions":[{"id":"` + fakeCloudSubscription + `","name":"Team Platform",` +
			`"state":"Enabled","user":{"name":"` + fakeCloudAccount + `","type":"user"},"isDefault":true,` +
			`"tenantId":"` + fakeCloudTenant + `","environmentName":"AzureCloud"}]}`,
		".azure/msal_token_cache.json": `{"AccessToken":{"secret":"` + sentinelSecret + `"}}`,

		".kube/config": "users:\n- name: staging\n  user:\n    token: " + sentinelSecret + "\n",
	})

	logFile = filepath.Join(home, "fake-tools.log")
	env = []string{
		"PATH=" + fakeTools(t, "gcloud", "az", "kubectl"),
		fakeToolLogEnv + "=" + logFile,
		// Explicit, so that nothing inherited (or %APPDATA% on Windows)
		// can point the CLIs' configuration anywhere else.
		"CLOUDSDK_CONFIG=" + filepath.Join(home, ".config", "gcloud"),
		"CLOUDSDK_ACTIVE_CONFIG_NAME=",
		"AZURE_CONFIG_DIR=" + filepath.Join(home, ".azure"),
		"KUBECONFIG=",
	}
	return home, env, logFile
}

// TestCloudDetailViewsReadLocalConfigurationOnly drives `status
// cloud-native gcp|azure|kubernetes` against fake CLIs and a throwaway
// configuration: each prints a summary with identifiers masked, never a
// token, and runs its CLI only for the version and the kubeconfig.
func TestCloudDetailViewsReadLocalConfigurationOnly(t *testing.T) {
	testCases := []struct {
		name string
		want []string
		// allowed are the only command lines the fake CLI may be run with.
		allowed []string
	}{
		{
			name: "gcp",
			want: []string{
				"GCP (gcloud 502.0.0)\n",
				"  Configuration:     work (1 of 2 configurations)\n",
				"  Account:           d********@example.test\n",
				"  Project:           ex********56\n",
				"  Region:            us-central1\n",
				"nothing was asked of the service",
			},
			allowed: []string{"gcloud version --format value(version)"},
		},
		{
			name: "azure",
			want: []string{
				"Azure (az 2.60.0)\n",
				"  Subscription:      Team Platform\n",
				"  Subscription ID:   00********44\n",
				"  Tenant ID:         99********55\n",
				"  Account:           d********@example.test (user)\n",
				"  Cloud:             AzureCloud\n",
			},
			allowed: []string{`az version --query "azure-cli" -o tsv`},
		},
		{
			name: "kubernetes",
			want: []string{
				"Kubernetes (kubectl 1.30.0, kustomize 5.0.4)\n",
				"  Current context:   arn:aws:eks:us-east-1:********:cluster/staging\n",
				"  Cluster:           arn:aws:eks:us-east-1:********:cluster/staging\n",
				"  Namespace:         payments\n",
				"  Contexts:          1\n",
			},
			allowed: []string{"kubectl version --client", "kubectl version --client -o json", "kubectl config view -o json"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			home, env, logFile := cloudHome(t)

			res := runIn(t, home, env, "status", "cloud-native", tc.name)
			if res.exitCode != 0 || res.stderr != "" {
				t.Fatalf("exit code = %d, stderr = %q; want 0 and nothing\n%s", res.exitCode, res.stderr, res.stdout)
			}
			stdout := strings.ReplaceAll(res.stdout, "\r\n", "\n")
			for _, want := range tc.want {
				if !strings.Contains(stdout, want) {
					t.Errorf("output lacks %q:\n%s", want, stdout)
				}
			}
			for _, forbidden := range []string{
				sentinelSecret, fakeCloudAccount, fakeCloudProject, fakeCloudSubscription, fakeCloudTenant, fakeAWSAccountID,
				"todo", "TODO", "https://",
			} {
				if strings.Contains(res.combined(), forbidden) {
					t.Errorf("output contains %q:\n%s", forbidden, res.combined())
				}
			}

			logged, err := os.ReadFile(logFile)
			if err != nil {
				t.Fatalf("the fake CLI was not run: %v", err)
			}
			for line := range strings.SplitSeq(strings.TrimSpace(string(logged)), "\n") {
				permitted := false
				for _, allowed := range tc.allowed {
					permitted = permitted || line == allowed
				}
				if !permitted {
					t.Errorf("the CLI was run as %q; only %q may be run (nothing that reaches an account or a cluster)", line, tc.allowed)
				}
			}
		})
	}
}

// TestCloudDetailViewsWithoutTheCLI: with nothing on PATH each view is the
// usual one-line notice and exit code 0, and it has no JSON form.
func TestCloudDetailViewsWithoutTheCLI(t *testing.T) {
	t.Parallel()

	for view, cli := range map[string]string{"gcp": "gcloud", "azure": "az", "kubernetes": "kubectl", "k8s": "kubectl"} {
		t.Run(view, func(t *testing.T) {
			t.Parallel()

			res := run(t, withoutTools(t), "status", "cloud-native", view)
			if res.exitCode != 0 || res.stderr != "" {
				t.Errorf("exit code = %d, stderr = %q; want 0 and nothing", res.exitCode, res.stderr)
			}
			if got := strings.ReplaceAll(res.stdout, "\r\n", "\n"); got != cli+": not installed\n" {
				t.Errorf("stdout = %q, want the one-line notice", res.stdout)
			}

			res = run(t, withoutTools(t), "status", "cloud-native", view, "--output", "json")
			if res.exitCode != 2 || res.stdout != "" || !strings.Contains(res.stderr, "has no json output") {
				t.Errorf("--output json: exit code = %d, stdout = %q, stderr = %q; want the usage error", res.exitCode, res.stdout, res.stderr)
			}
		})
	}
}

// TestCloudCLIThatWasNeverSetUpIsNotRun: gcloud and az create their
// configuration directory when first run, so without one they are reported
// and left alone.
func TestCloudCLIThatWasNeverSetUpIsNotRun(t *testing.T) {
	for view, want := range map[string]string{
		"gcp":   "gcloud: installed, not configured (no configuration directory; run 'gcloud init')\n",
		"azure": "az: installed, not configured (no configuration directory; run 'az login')\n",
	} {
		t.Run(view, func(t *testing.T) {
			home := throwawayHome(t)
			logFile := filepath.Join(home, "fake-tools.log")
			env := []string{
				"PATH=" + fakeTools(t, "gcloud", "az"),
				fakeToolLogEnv + "=" + logFile,
				"CLOUDSDK_CONFIG=" + filepath.Join(home, "no-gcloud"),
				"AZURE_CONFIG_DIR=" + filepath.Join(home, "no-azure"),
			}

			res := runIn(t, home, env, "status", "cloud-native", view)
			if res.exitCode != 0 {
				t.Fatalf("exit code = %d, want 0\n%s", res.exitCode, res.combined())
			}
			if got := strings.ReplaceAll(res.stdout, "\r\n", "\n"); got != want {
				t.Errorf("stdout = %q, want %q", got, want)
			}
			if logged, err := os.ReadFile(logFile); err == nil {
				t.Errorf("the CLI was run although it was never set up:\n%s", logged)
			}
		})
	}
}
