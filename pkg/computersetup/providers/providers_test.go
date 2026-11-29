package providers

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/aallbrig/allbctl/pkg/computersetup/dotfiles"
	"github.com/aallbrig/allbctl/pkg/model"
	"github.com/aallbrig/allbctl/pkg/osagnostic"
)

// Building a configuration only describes the desired state; nothing here
// validates or installs it, so no test touches the real machine.

func names(configs []model.IMachineConfiguration) []string {
	result := make([]string, 0, len(configs))
	for _, config := range configs {
		result = append(result, config.Name())
	}
	return result
}

// group returns the named group from a provider's configuration.
func group(t *testing.T, configs []model.IMachineConfiguration, name string) model.MachineConfigurationGroup {
	t.Helper()
	for _, config := range configs {
		if candidate, ok := config.(model.MachineConfigurationGroup); ok && candidate.GroupName == name {
			return candidate
		}
	}
	t.Fatalf("no group named %q in %v", name, names(configs))
	return model.MachineConfigurationGroup{}
}

// tool returns the named command from the Required Tools group.
func tool(t *testing.T, configs []model.IMachineConfiguration, command string) *osagnostic.InstallableCommand {
	t.Helper()
	for _, config := range group(t, configs, "Required Tools").Configs {
		if candidate, ok := config.(*osagnostic.InstallableCommand); ok && candidate.CommandName == command {
			return candidate
		}
	}
	t.Fatalf("no required tool named %q", command)
	return nil
}

func fakeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

func TestProvidersShareTheSameSections(t *testing.T) {
	fakeHome(t)

	testCases := []struct {
		name     string
		provider model.IMachineConfigurationProvider
		want     []string
	}{
		{
			name:     "linux",
			provider: LinuxConfigurationProvider{},
			want:     []string{"Expected Directories", "Required Tools", "SSH Configuration", "Dotfiles", "Shell Config Tools"},
		},
		{
			name:     "windows",
			provider: WindowsConfigurationProvider{},
			want:     []string{"Expected Directories", "Required Tools", "SSH Configuration", "Dotfiles", "Shell Config Tools"},
		},
		{
			name:     "macOS",
			provider: MacbookConfigurationProvider{},
			want: []string{
				"Expected Directories", "Required Tools", "SSH Configuration",
				"Expected Environment Variables", "Dotfiles", "Shell Config Tools",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := names(tc.provider.GetConfiguration()); !slices.Equal(got, tc.want) {
				t.Errorf("sections = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestExpectedDirectoriesLiveUnderHome(t *testing.T) {
	home := fakeHome(t)

	testCases := []struct {
		name     string
		provider model.IMachineConfigurationProvider
		want     []string
	}{
		{"linux", LinuxConfigurationProvider{}, []string{"src"}},
		{"windows", WindowsConfigurationProvider{}, []string{"src"}},
		{"macOS", MacbookConfigurationProvider{}, []string{"src", "bin"}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, config := range group(t, tc.provider.GetConfiguration(), "Expected Directories").Configs {
				directory, ok := config.(*osagnostic.ExpectedDirectory)
				if !ok {
					t.Fatalf("unexpected member %T", config)
				}
				got = append(got, directory.Path)
			}

			want := make([]string, 0, len(tc.want))
			for _, name := range tc.want {
				want = append(want, filepath.Join(home, name))
			}
			if !slices.Equal(got, want) {
				t.Errorf("directories = %v, want %v", got, want)
			}
		})
	}
}

func TestRequiredToolPackages(t *testing.T) {
	fakeHome(t)

	linux := LinuxConfigurationProvider{}.GetConfiguration()
	if got := tool(t, linux, "git").LinuxPackages["apt"]; got != "git" {
		t.Errorf("linux git via apt = %q, want %q", got, "git")
	}
	// The GitHub CLI is packaged under a different name on Arch and Alpine.
	gh := tool(t, linux, "gh")
	for manager, want := range map[string]string{"apt": "gh", "pacman": "github-cli", "apk": "github-cli", "generic": "gh"} {
		if got := gh.LinuxPackages[manager]; got != want {
			t.Errorf("linux gh via %s = %q, want %q", manager, got, want)
		}
	}

	macOS := MacbookConfigurationProvider{}.GetConfiguration()
	if got := tool(t, macOS, "gh").MacOSPackage; got != "gh" {
		t.Errorf("macOS gh = %q, want %q", got, "gh")
	}

	windows := WindowsConfigurationProvider{}.GetConfiguration()
	if got := tool(t, windows, "git").WindowsPackages["winget"]; got != "Git.Git" {
		t.Errorf("windows git via winget = %q, want %q", got, "Git.Git")
	}
	if got := tool(t, windows, "gh").WindowsPackages["winget"]; got != "GitHub.cli" {
		t.Errorf("windows gh via winget = %q, want %q", got, "GitHub.cli")
	}
}

func TestDotfilesAreClonedUnderHomeSrc(t *testing.T) {
	home := fakeHome(t)

	for _, provider := range []model.IMachineConfigurationProvider{
		LinuxConfigurationProvider{}, MacbookConfigurationProvider{}, WindowsConfigurationProvider{},
	} {
		members := group(t, provider.GetConfiguration(), "Dotfiles").Configs
		if len(members) != 1 {
			t.Fatalf("%T: Dotfiles has %d members, want 1", provider, len(members))
		}
		setup, ok := members[0].(*dotfiles.Setup)
		if !ok {
			t.Fatalf("%T: unexpected member %T", provider, members[0])
		}
		if want := filepath.Join(home, "src", "dotfiles"); setup.LocalPath != want {
			t.Errorf("%T: LocalPath = %q, want %q", provider, setup.LocalPath, want)
		}
		if setup.InstallScript != "./fresh.sh" {
			t.Errorf("%T: InstallScript = %q, want %q", provider, setup.InstallScript, "./fresh.sh")
		}
	}
}

func TestMacEnvironmentVariableCallbacksOnlyAdvise(t *testing.T) {
	fakeHome(t)

	members := group(t, MacbookConfigurationProvider{}.GetConfiguration(), "Expected Environment Variables").Configs
	if len(members) != 1 {
		t.Fatalf("got %d members, want 1", len(members))
	}
	envVar, ok := members[0].(osagnostic.ExpectedEnvVar)
	if !ok {
		t.Fatalf("unexpected member %T", members[0])
	}

	if envVar.Key != "GITHUB_TOKEN" {
		t.Errorf("Key = %q, want %q", envVar.Key, "GITHUB_TOKEN")
	}
	// allbctl cannot edit the parent shell's environment: both callbacks
	// only print guidance and must succeed.
	if err := envVar.OnInstall(); err != nil {
		t.Errorf("OnInstall() = %v, want nil", err)
	}
	if err := envVar.OnUninstall(); err != nil {
		t.Errorf("OnUninstall() = %v, want nil", err)
	}
}
