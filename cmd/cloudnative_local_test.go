package cmd

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aallbrig/allbctl/pkg/redact"
)

// cloudTestSentinel stands for a token in a file the detail views must never
// open, or in output they must never repeat.
const cloudTestSentinel = "cloud-sentinel-never-printed"

// Identifiers of the fixtures; none of them may be printed in full.
const (
	fixtureGCPAccount     = "dev.person@example.test"
	fixtureGCPProject     = "example-project-123456"
	fixtureSubscriptionID = "00000000-1111-2222-3333-444444444444"
	fixtureTenantID       = "99999999-8888-7777-6666-555555555555"
	fixtureAWSAccountID   = "123456789012"
)

// fakeCloudHost is a machine with the given CLIs installed, their state
// directories under home, and the given files.
type fakeCloudHost struct {
	home      string
	installed []string
	versions  map[string]string
	// dirs are the state directories that exist, by toolHome.homeDir.
	dirs  map[string]string
	files map[string]string
	env   map[string]string
	// kubeView is what `kubectl config view -o json` prints.
	kubeView  string
	kustomize string

	// ran lists the CLIs that were executed.
	ran []string
	// read lists the files that were opened.
	read []string
}

func (f *fakeCloudHost) host() cloudDetailHost {
	return cloudDetailHost{
		installed: func(bin string) bool { return slices.Contains(f.installed, bin) },
		version: func(_ context.Context, cli string) string {
			f.ran = append(f.ran, cli+" version")
			return f.versions[cli]
		},
		configDir: func(home toolHome) string { return f.dirs[home.homeDir] },
		readFile: func(path string) []byte {
			f.read = append(f.read, path)
			content, exists := f.files[path]
			if !exists {
				return nil
			}
			return []byte(content)
		},
		fileExists: func(path string) bool {
			_, exists := f.files[path]
			return exists
		},
		fileNames: func(dir string) []string {
			var names []string
			for path := range f.files {
				if filepath.Dir(path) == dir {
					names = append(names, filepath.Base(path))
				}
			}
			slices.Sort(names)
			return names
		},
		getenv:   func(key string) string { return f.env[key] },
		userHome: f.home,
		kubeConfigView: func(context.Context) []byte {
			f.ran = append(f.ran, "kubectl config view")
			return []byte(f.kubeView)
		},
		kustomizeVersion: func(context.Context) string { return f.kustomize },
	}
}

// assertNothingIdentifying fails when a rendered view holds a secret or an
// identifier in full.
func assertNothingIdentifying(t *testing.T, rendered string) {
	t.Helper()
	for _, forbidden := range []string{
		cloudTestSentinel, fixtureGCPAccount, fixtureGCPProject, fixtureSubscriptionID, fixtureTenantID, fixtureAWSAccountID,
		"dev.person", "https://",
	} {
		if strings.Contains(rendered, forbidden) {
			t.Errorf("the view prints %q in full:\n%s", forbidden, rendered)
		}
	}
}

func gcloudFixture() *fakeCloudHost {
	home := filepath.FromSlash("/home/dev")
	dir := filepath.Join(home, ".config", "gcloud")
	return &fakeCloudHost{
		home:      home,
		installed: []string{cliGCloud},
		versions:  map[string]string{cliGCloud: "502.0.0"},
		dirs:      map[string]string{gcloudHome.homeDir: dir},
		files: map[string]string{
			filepath.Join(dir, "active_config"):                    "work\n",
			filepath.Join(dir, "configurations", "config_default"): "[core]\naccount = other@example.test\n",
			filepath.Join(dir, "configurations", "config_work"): "[core]\n" +
				"account = " + fixtureGCPAccount + "\n" +
				"project = " + fixtureGCPProject + "\n" +
				"\n# comment = ignored\n[compute]\nregion = us-central1\nzone = us-central1-a\n",
			// Present, and never to be opened.
			filepath.Join(dir, "credentials.db"):                       cloudTestSentinel,
			filepath.Join(dir, "access_tokens.db"):                     cloudTestSentinel,
			filepath.Join(dir, "application_default_credentials.json"): `{"refresh_token":"` + cloudTestSentinel + `"}`,
		},
	}
}

func TestRenderGCPDetail(t *testing.T) {
	fixture := gcloudFixture()
	got := renderGCPDetail(t.Context(), fixture.host())

	want := "GCP (gcloud 502.0.0)\n" +
		"  Config directory:  " + filepath.FromSlash("~/.config/gcloud") + "\n" +
		"  Configuration:     work (1 of 2 configurations)\n" +
		"  Account:           d" + redact.Mask + "@example.test\n" +
		"  Project:           ex" + redact.Mask + "56\n" +
		"  Region:            us-central1\n" +
		"  Zone:              us-central1-a\n" +
		"  Read from the local gcloud configuration only; nothing was asked of the service.\n"
	assertText(t, got, want)
	assertNothingIdentifying(t, got)

	for _, opened := range fixture.read {
		if base := filepath.Base(opened); base != "active_config" && !strings.HasPrefix(base, "config_") {
			t.Errorf("the view opened %s; only active_config and the configuration may be read", base)
		}
	}
}

func TestRenderGCPDetail_States(t *testing.T) {
	t.Run("not installed", func(t *testing.T) {
		fixture := &fakeCloudHost{}
		assertText(t, renderGCPDetail(t.Context(), fixture.host()), "gcloud: not installed\n")
	})

	t.Run("installed but never set up is not run", func(t *testing.T) {
		fixture := &fakeCloudHost{installed: []string{cliGCloud}}
		got := renderGCPDetail(t.Context(), fixture.host())
		assertText(t, got, "gcloud: installed, not configured (no configuration directory; run 'gcloud init')\n")
		if len(fixture.ran) != 0 {
			t.Errorf("gcloud was run (%v) although it has no configuration directory to create", fixture.ran)
		}
	})

	t.Run("configured without an account or a project", func(t *testing.T) {
		fixture := gcloudFixture()
		fixture.files = map[string]string{}
		got := renderGCPDetail(t.Context(), fixture.host())
		for _, want := range []string{
			"  Configuration:     default\n",
			"  Account:           none (run 'gcloud auth login')\n",
			"  Project:           none (run 'gcloud config set project')\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in:\n%s", want, got)
			}
		}
	})

	t.Run("the environment picks the configuration", func(t *testing.T) {
		fixture := gcloudFixture()
		fixture.env = map[string]string{gcloudActiveConfigEnv: "default"}
		got := renderGCPDetail(t.Context(), fixture.host())
		if !strings.Contains(got, "  Configuration:     default (1 of 2 configurations)\n") ||
			!strings.Contains(got, "  Account:           o"+redact.Mask+"@example.test\n") {
			t.Errorf("want the configuration named by %s:\n%s", gcloudActiveConfigEnv, got)
		}
	})
}

func TestParseINI(t *testing.T) {
	got := parseINI("top = level\n[core]\naccount = a@example.test\n; note\n# note = x\nbroken line\n[compute]\nzone=z1\n")
	if got["core"]["account"] != "a@example.test" || got["compute"]["zone"] != "z1" || got[""]["top"] != "level" {
		t.Errorf("parseINI() = %v", got)
	}
	if _, kept := got["core"]["# note"]; kept {
		t.Errorf("parseINI() kept a comment: %v", got)
	}
}

// sampleAzureProfile is azureProfile.json as `az login` writes it, byte
// order mark included.
const sampleAzureProfile = utf8BOM + `{
  "installationId": "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
  "subscriptions": [
    {
      "id": "11111111-0000-0000-0000-000000000000",
      "name": "Sandbox",
      "state": "Enabled",
      "user": {"name": "other@example.test", "type": "user"},
      "isDefault": false,
      "tenantId": "` + fixtureTenantID + `",
      "environmentName": "AzureCloud"
    },
    {
      "id": "` + fixtureSubscriptionID + `",
      "name": "Team Platform",
      "state": "Enabled",
      "user": {"name": "` + fixtureGCPAccount + `", "type": "user"},
      "isDefault": true,
      "tenantId": "` + fixtureTenantID + `",
      "environmentName": "AzureCloud"
    }
  ]
}`

func azureFixture(profile string) *fakeCloudHost {
	home := filepath.FromSlash("/home/dev")
	dir := filepath.Join(home, ".azure")
	fixture := &fakeCloudHost{
		home:      home,
		installed: []string{cliAzure},
		versions:  map[string]string{cliAzure: "2.60.0"},
		dirs:      map[string]string{azureHome.homeDir: dir},
		files: map[string]string{
			// Present, and never to be opened.
			filepath.Join(dir, "msal_token_cache.json"): `{"AccessToken":{"secret":"` + cloudTestSentinel + `"}}`,
		},
	}
	if profile != "" {
		fixture.files[filepath.Join(dir, azureProfileFile)] = profile
	}
	return fixture
}

func TestRenderAzureDetail(t *testing.T) {
	fixture := azureFixture(sampleAzureProfile)
	got := renderAzureDetail(t.Context(), fixture.host())

	want := "Azure (az 2.60.0)\n" +
		"  Config directory:  " + filepath.FromSlash("~/.azure") + "\n" +
		"  Subscription:      Team Platform (1 of 2 subscriptions)\n" +
		"  Subscription ID:   00" + redact.Mask + "44\n" +
		"  Tenant ID:         99" + redact.Mask + "55\n" +
		"  Account:           d" + redact.Mask + "@example.test (user)\n" +
		"  Cloud:             AzureCloud\n" +
		"  State:             Enabled\n" +
		"  Read from the local az configuration only; nothing was asked of the service.\n"
	assertText(t, got, want)
	assertNothingIdentifying(t, got)

	for _, opened := range fixture.read {
		if filepath.Base(opened) != azureProfileFile {
			t.Errorf("the view opened %s; only %s may be read", filepath.Base(opened), azureProfileFile)
		}
	}
}

func TestRenderAzureDetail_States(t *testing.T) {
	t.Run("not installed", func(t *testing.T) {
		fixture := &fakeCloudHost{}
		assertText(t, renderAzureDetail(t.Context(), fixture.host()), "az: not installed\n")
	})

	t.Run("installed but never set up is not run", func(t *testing.T) {
		fixture := &fakeCloudHost{installed: []string{cliAzure}}
		got := renderAzureDetail(t.Context(), fixture.host())
		assertText(t, got, "az: installed, not configured (no configuration directory; run 'az login')\n")
		if len(fixture.ran) != 0 {
			t.Errorf("az was run (%v) although it has no configuration directory", fixture.ran)
		}
	})

	for name, profile := range map[string]string{
		"no profile file":        "",
		"signed out":             `{"subscriptions": []}`,
		"a damaged profile file": `{"subscriptions": [`,
	} {
		t.Run(name, func(t *testing.T) {
			got := renderAzureDetail(t.Context(), azureFixture(profile).host())
			if !strings.Contains(got, "  Subscription:      none (run 'az login')\n") {
				t.Errorf("want the view to say nobody is signed in:\n%s", got)
			}
		})
	}

	t.Run("the first subscription stands in when none is the default", func(t *testing.T) {
		profile := `{"subscriptions": [{"id": "` + fixtureSubscriptionID + `", "name": "Only",
			"user": {"name": "sp-id-0123456789", "type": "servicePrincipal"}}]}`
		got := renderAzureDetail(t.Context(), azureFixture(profile).host())
		for _, want := range []string{
			"  Subscription:      Only\n",
			"  Account:           sp" + redact.Mask + "89 (servicePrincipal)\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in:\n%s", want, got)
			}
		}
	})
}

// sampleKubeConfigView is `kubectl config view -o json` for three contexts.
// kubectl already replaces secrets with placeholders; a token is put back
// here to prove the view would not repeat one.
const sampleKubeConfigView = `{
  "kind": "Config",
  "apiVersion": "v1",
  "preferences": {},
  "clusters": [
    {"name": "kind-dev", "cluster": {"server": "https://127.0.0.1:6443", "certificate-authority-data": "DATA+OMITTED"}},
    {"name": "arn:aws:eks:us-east-1:` + fixtureAWSAccountID + `:cluster/staging",
     "cluster": {"server": "https://EXAMPLE.gr7.us-east-1.eks.amazonaws.com"}}
  ],
  "users": [
    {"name": "kind-dev", "user": {"token": "` + cloudTestSentinel + `", "client-key-data": "DATA+OMITTED"}}
  ],
  "contexts": [
    {"name": "kind-dev", "context": {"cluster": "kind-dev", "user": "kind-dev"}},
    {"name": "arn:aws:eks:us-east-1:` + fixtureAWSAccountID + `:cluster/staging",
     "context": {"cluster": "arn:aws:eks:us-east-1:` + fixtureAWSAccountID + `:cluster/staging",
                 "user": "staging", "namespace": "payments"}},
    {"name": "gke_` + fixtureGCPProject + `_us-central1_prod",
     "context": {"cluster": "gke_` + fixtureGCPProject + `_us-central1_prod", "user": "prod"}}
  ],
  "current-context": "arn:aws:eks:us-east-1:` + fixtureAWSAccountID + `:cluster/staging"
}`

func kubeFixture(view string) *fakeCloudHost {
	home := filepath.FromSlash("/home/dev")
	return &fakeCloudHost{
		home:      home,
		installed: []string{cliKubectl},
		versions:  map[string]string{cliKubectl: "1.30.0"},
		kustomize: "5.0.4",
		files:     map[string]string{filepath.Join(home, ".kube", "config"): "users: [{token: " + cloudTestSentinel + "}]"},
		kubeView:  view,
	}
}

func TestRenderKubernetesDetail(t *testing.T) {
	fixture := kubeFixture(sampleKubeConfigView)
	got := renderKubernetesDetail(t.Context(), fixture.host())

	want := "Kubernetes (kubectl 1.30.0, kustomize 5.0.4)\n" +
		"  Kubeconfig:        " + filepath.FromSlash("~/.kube/config") + "\n" +
		"  Current context:   arn:aws:eks:us-east-1:" + redact.Mask + ":cluster/staging (1 of 3 contexts)\n" +
		"  Cluster:           arn:aws:eks:us-east-1:" + redact.Mask + ":cluster/staging\n" +
		"  Namespace:         payments\n" +
		"  Contexts:          3\n" +
		"  Clusters:          2\n" +
		"  Read from the local kubeconfig only; nothing was asked of the service.\n"
	assertText(t, got, want)
	assertNothingIdentifying(t, got)

	if len(fixture.read) != 0 {
		t.Errorf("the view opened %v itself; the kubeconfig holds credentials and is only read through kubectl", fixture.read)
	}
}

func TestRenderKubernetesDetail_States(t *testing.T) {
	t.Run("not installed", func(t *testing.T) {
		fixture := &fakeCloudHost{}
		assertText(t, renderKubernetesDetail(t.Context(), fixture.host()), "kubectl: not installed\n")
	})

	t.Run("no kubeconfig: kubectl is not asked for one", func(t *testing.T) {
		fixture := kubeFixture("")
		fixture.files = nil
		got := renderKubernetesDetail(t.Context(), fixture.host())
		want := "Kubernetes (kubectl 1.30.0, kustomize 5.0.4)\n" +
			"  Kubeconfig:        none (" + filepath.FromSlash("~/.kube/config") + " does not exist)\n" +
			"  Current context:   none\n" +
			"  Read from the local kubeconfig only; nothing was asked of the service.\n"
		assertText(t, got, want)
		if slices.Contains(fixture.ran, "kubectl config view") {
			t.Error("kubectl config view was run without a kubeconfig")
		}
	})

	t.Run("a GKE context with the default namespace", func(t *testing.T) {
		view := strings.Replace(sampleKubeConfigView,
			`"current-context": "arn:aws:eks:us-east-1:`+fixtureAWSAccountID+`:cluster/staging"`,
			`"current-context": "gke_`+fixtureGCPProject+`_us-central1_prod"`, 1)
		got := renderKubernetesDetail(t.Context(), kubeFixture(view).host())
		for _, want := range []string{
			"  Current context:   gke_ex" + redact.Mask + "56_us-central1_prod (1 of 3 contexts)\n",
			"  Namespace:         default\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in:\n%s", want, got)
			}
		}
		assertNothingIdentifying(t, got)
	})

	t.Run("contexts but none selected", func(t *testing.T) {
		got := renderKubernetesDetail(t.Context(), kubeFixture(`{"contexts": [{"name": "kind-dev"}], "current-context": ""}`).host())
		if !strings.Contains(got, "  Current context:   none (run 'kubectl config use-context')\n") ||
			!strings.Contains(got, "  Contexts:          1\n") {
			t.Errorf("unexpected view:\n%s", got)
		}
	})

	t.Run("kubectl prints nothing usable", func(t *testing.T) {
		got := renderKubernetesDetail(t.Context(), kubeFixture("error: bad kubeconfig").host())
		if !strings.Contains(got, "  Contexts:          0\n") {
			t.Errorf("unexpected view:\n%s", got)
		}
	})

	t.Run("KUBECONFIG lists the files", func(t *testing.T) {
		fixture := kubeFixture(sampleKubeConfigView)
		present := filepath.FromSlash("/work/kube/a.yaml")
		fixture.files = map[string]string{present: "contexts: []"}
		fixture.env = map[string]string{
			kubeconfigEnv: strings.Join([]string{present, filepath.FromSlash("/work/kube/missing.yaml")}, string(filepath.ListSeparator)),
		}
		got := renderKubernetesDetail(t.Context(), fixture.host())
		if !strings.Contains(got, "  Kubeconfig:        $KUBECONFIG (1 of 2 files present)\n") {
			t.Errorf("unexpected kubeconfig line:\n%s", got)
		}
	})
}

func TestAbbreviateHome(t *testing.T) {
	home := filepath.FromSlash("/home/dev")
	tests := map[string]string{
		filepath.Join(home, ".kube", "config"): filepath.FromSlash("~/.kube/config"),
		home:                                   "~",
		home + "eloper":                        home + "eloper",
		filepath.FromSlash("/etc/kube"):        filepath.FromSlash("/etc/kube"),
	}
	for path, want := range tests {
		if got := abbreviateHome(path, home); got != want {
			t.Errorf("abbreviateHome(%q) = %q, want %q", path, got, want)
		}
	}
	if got := abbreviateHome("/etc/kube", ""); got != "/etc/kube" {
		t.Errorf("abbreviateHome() without a home = %q", got)
	}
}

// A released command must not print a placeholder.
func TestNoCloudNativeSubcommandIsAStub(t *testing.T) {
	for _, sub := range CloudNativeCmd.Commands() {
		for _, text := range []string{sub.Short, sub.Long} {
			lower := strings.ToLower(text)
			if strings.Contains(lower, "todo") || strings.Contains(lower, "implementation pending") {
				t.Errorf("%s still describes itself as unimplemented: %q", sub.CommandPath(), text)
			}
		}
	}
}
