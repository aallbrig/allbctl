package computersetup

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/aallbrig/allbctl/pkg/computersetup/providers"
	"github.com/aallbrig/allbctl/pkg/model"
)

// spyConfiguration records the lifecycle calls made on it and returns
// canned errors. Nothing on the machine is touched.
type spyConfiguration struct {
	name         string
	validateErr  error
	installErr   error
	uninstallErr error
	calls        *[]string
}

func (s spyConfiguration) record(call string) {
	if s.calls != nil {
		*s.calls = append(*s.calls, s.name+"."+call)
	}
}

func (s spyConfiguration) Name() string { return s.name }

func (s spyConfiguration) Validate(context.Context) (*bytes.Buffer, error) {
	s.record("validate")
	return bytes.NewBufferString("validated " + s.name), s.validateErr
}

func (s spyConfiguration) Install(context.Context) (*bytes.Buffer, error) {
	s.record("install")
	return bytes.NewBufferString("installed " + s.name), s.installErr
}

func (s spyConfiguration) Uninstall(context.Context) (*bytes.Buffer, error) {
	s.record("uninstall")
	return bytes.NewBufferString("uninstalled " + s.name), s.uninstallErr
}

var errSpy = errors.New("spy failure")

func TestTweaker_ConfigurationStatus(t *testing.T) {
	var calls []string
	sut := NewMachineTweaker([]model.IMachineConfiguration{
		spyConfiguration{name: "ok", calls: &calls},
		spyConfiguration{name: "broken", validateErr: errSpy, calls: &calls},
	})

	errs, out := sut.ConfigurationStatus(t.Context())

	if want := []string{"ok.validate", "broken.validate"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v, want %v (status must only validate)", calls, want)
	}
	if len(errs) != 1 || errs[0].Step != "broken" || !errors.Is(errs[0].Err, errSpy) {
		t.Errorf("errs = %v, want exactly the validation failure", errs)
	}
	want := "ok\n-----\nvalidated ok\nbroken\n-----\nvalidated broken\n"
	if got := out.String(); got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

func TestTweaker_ApplyConfiguration(t *testing.T) {
	var calls []string
	sut := NewMachineTweaker([]model.IMachineConfiguration{
		spyConfiguration{name: "present", calls: &calls},
		spyConfiguration{name: "missing", validateErr: errors.New("absent"), calls: &calls},
		spyConfiguration{name: "stuck", validateErr: errors.New("absent"), installErr: errSpy, calls: &calls},
	})

	errs, out := sut.ApplyConfiguration(t.Context())

	wantCalls := []string{
		"present.validate",
		"missing.validate", "missing.install",
		"stuck.validate", "stuck.install",
	}
	if !slices.Equal(calls, wantCalls) {
		t.Errorf("calls = %v, want %v", calls, wantCalls)
	}
	if len(errs) != 1 || errs[0].Step != "stuck" || !errors.Is(errs[0].Err, errSpy) {
		t.Errorf("errs = %v, want exactly the install failure", errs)
	}
	for _, fragment := range []string{
		"Applying configuration: present\nvalidated present\n",
		"Applying configuration: missing\nvalidated missing\ninstalled missing\n",
	} {
		if !strings.Contains(out.String(), fragment) {
			t.Errorf("output = %q, want it to contain %q", out, fragment)
		}
	}
}

func TestTweaker_ResetConfigurationRunsInReverse(t *testing.T) {
	var calls []string
	sut := NewMachineTweaker([]model.IMachineConfiguration{
		spyConfiguration{name: "first", uninstallErr: errSpy, calls: &calls},
		spyConfiguration{name: "second", calls: &calls},
	})

	errs, out := sut.ResetConfiguration(t.Context())

	if want := []string{"second.uninstall", "first.uninstall"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v, want %v", calls, want)
	}
	if len(errs) != 1 || errs[0].Step != "first" || !errors.Is(errs[0].Err, errSpy) {
		t.Errorf("errs = %v, want exactly the uninstall failure", errs)
	}
	if got, want := out.String(), "uninstalled second\nuninstalled first\n"; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

func TestTweaker_NamesTheFailedMembersOfAGroup(t *testing.T) {
	sut := NewMachineTweaker([]model.IMachineConfiguration{
		model.MachineConfigurationGroup{
			GroupName: "Directories",
			Configs: []model.IMachineConfiguration{
				spyConfiguration{name: "kept", uninstallErr: errSpy},
				spyConfiguration{name: "removed"},
			},
		},
	})

	failures, _ := sut.ResetConfiguration(t.Context())

	if len(failures) != 1 || failures[0].Step != "kept" || !errors.Is(failures[0].Err, errSpy) {
		t.Errorf("failures = %v, want the group broken down to its failed member \"kept\"", failures)
	}
}

// ctxKey is a private context key type for the propagation test.
type ctxKey struct{}

type contextProbe struct {
	spyConfiguration
	seen *[]any
}

func (c contextProbe) Validate(ctx context.Context) (*bytes.Buffer, error) {
	*c.seen = append(*c.seen, ctx.Value(ctxKey{}))
	return bytes.NewBufferString(""), errors.New("force install")
}

func (c contextProbe) Install(ctx context.Context) (*bytes.Buffer, error) {
	*c.seen = append(*c.seen, ctx.Value(ctxKey{}))
	return bytes.NewBufferString(""), nil
}

func (c contextProbe) Uninstall(ctx context.Context) (*bytes.Buffer, error) {
	*c.seen = append(*c.seen, ctx.Value(ctxKey{}))
	return bytes.NewBufferString(""), nil
}

func TestTweaker_PassesTheCallersContext(t *testing.T) {
	var seen []any
	sut := NewMachineTweaker([]model.IMachineConfiguration{contextProbe{seen: &seen}})
	ctx := context.WithValue(t.Context(), ctxKey{}, "marker")

	sut.ConfigurationStatus(ctx)
	sut.ApplyConfiguration(ctx)
	sut.ResetConfiguration(ctx)

	// status: validate; apply: validate + install; reset: uninstall
	if len(seen) != 4 {
		t.Fatalf("configuration was called %d time(s), want 4", len(seen))
	}
	for i, value := range seen {
		if value != "marker" {
			t.Errorf("call %d did not receive the caller's context", i)
		}
	}
}

func TestMachineIdentifier(t *testing.T) {
	identifier := MachineIdentifier{}

	if got := identifier.GetCurrentOperatingSystem(); got != runtime.GOOS {
		t.Errorf("GetCurrentOperatingSystem() = %q, want %q", got, runtime.GOOS)
	}

	if _, ok := identifier.ConfigurationProviderForOperatingSystem("windows").(providers.WindowsConfigurationProvider); !ok {
		t.Error("windows should map to WindowsConfigurationProvider")
	}
	if _, ok := identifier.ConfigurationProviderForOperatingSystem("darwin").(providers.MacbookConfigurationProvider); !ok {
		t.Error("darwin should map to MacbookConfigurationProvider")
	}
	if _, ok := identifier.ConfigurationProviderForOperatingSystem("linux").(providers.LinuxConfigurationProvider); !ok {
		t.Error("linux should map to LinuxConfigurationProvider")
	}
	if got := identifier.ConfigurationProviderForOperatingSystem("plan9"); got != nil {
		t.Errorf("an unsupported OS should have no provider, got %T", got)
	}
}

func names(configs []model.IMachineConfiguration) []string {
	result := make([]string, 0, len(configs))
	for _, config := range configs {
		result = append(result, config.Name())
	}
	return result
}

func TestFilterOutSSHKeyRegistration(t *testing.T) {
	registration := spyConfiguration{name: "SSH Key GitHub Registration"}
	configs := []model.IMachineConfiguration{
		model.MachineConfigurationGroup{
			GroupName: "Required Tools",
			Configs:   []model.IMachineConfiguration{spyConfiguration{name: "git"}},
		},
		// Dropped wholesale by its group name.
		model.MachineConfigurationGroup{
			GroupName: "SSH Configuration",
			Configs:   []model.IMachineConfiguration{registration},
		},
		// Keeps its other member.
		model.MachineConfigurationGroup{
			GroupName: "Mixed",
			Configs:   []model.IMachineConfiguration{registration, spyConfiguration{name: "keep"}},
		},
		// Left empty by the filter, so dropped.
		model.MachineConfigurationGroup{
			GroupName: "Only Registration",
			Configs:   []model.IMachineConfiguration{registration},
		},
		// Top-level, outside any group.
		registration,
		spyConfiguration{name: "standalone"},
	}

	filtered := FilterOutSSHKeyRegistration(configs)

	if got, want := names(filtered), []string{"Required Tools", "Mixed", "standalone"}; !slices.Equal(got, want) {
		t.Fatalf("filtered = %v, want %v", got, want)
	}
	mixed, ok := filtered[1].(model.MachineConfigurationGroup)
	if !ok {
		t.Fatalf("filtered[1] is %T, want a group", filtered[1])
	}
	if got, want := names(mixed.Configs), []string{"keep"}; !slices.Equal(got, want) {
		t.Errorf("Mixed members = %v, want %v", got, want)
	}
	// The input must not be modified.
	original, ok := configs[2].(model.MachineConfigurationGroup)
	if !ok || len(original.Configs) != 2 {
		t.Error("FilterOutSSHKeyRegistration modified its input")
	}
}

func TestFilterOutSSHKeyRegistration_RealProviders(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	for _, goos := range []string{"linux", "darwin", "windows"} {
		provider := MachineIdentifier{}.ConfigurationProviderForOperatingSystem(goos)
		filtered := FilterOutSSHKeyRegistration(provider.GetConfiguration())

		if slices.Contains(names(filtered), "SSH Configuration") {
			t.Errorf("%s: SSH Configuration survived the filter", goos)
		}
		if len(filtered) != len(provider.GetConfiguration())-1 {
			t.Errorf("%s: filter removed more than the SSH group", goos)
		}
	}
}
