package model_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aallbrig/allbctl/pkg/model"
)

// fakeConfig records which lifecycle methods were called and returns canned
// results.
type fakeConfig struct {
	name         string
	validateErr  error
	installErr   error
	uninstallErr error
	calls        *[]string
}

func (f fakeConfig) record(call string) {
	if f.calls != nil {
		*f.calls = append(*f.calls, f.name+"."+call)
	}
}

func (f fakeConfig) Name() string { return f.name }

func (f fakeConfig) Validate(context.Context) (*bytes.Buffer, error) {
	f.record("validate")
	return bytes.NewBufferString("validated " + f.name), f.validateErr
}

func (f fakeConfig) Install(context.Context) (*bytes.Buffer, error) {
	f.record("install")
	return bytes.NewBufferString("installed " + f.name), f.installErr
}

func (f fakeConfig) Uninstall(context.Context) (*bytes.Buffer, error) {
	f.record("uninstall")
	return bytes.NewBufferString("uninstalled " + f.name), f.uninstallErr
}

var errBoom = errors.New("boom")

func TestGroupName(t *testing.T) {
	group := model.MachineConfigurationGroup{GroupName: "Tools"}
	if got := group.Name(); got != "Tools" {
		t.Errorf("Name() = %q, want %q", got, "Tools")
	}
}

func TestEmptyGroupIsAnError(t *testing.T) {
	group := model.MachineConfigurationGroup{GroupName: "Tools"}
	ctx := context.Background()

	operations := map[string]func(context.Context) (*bytes.Buffer, error){
		"Validate":  group.Validate,
		"Install":   group.Install,
		"Uninstall": group.Uninstall,
	}
	for name, operation := range operations {
		out, err := operation(ctx)
		if err == nil || !strings.Contains(err.Error(), "Tools No configuration for section") {
			t.Errorf("%s on an empty group: err = %v, want a 'No configuration' error", name, err)
		}
		if out == nil {
			t.Errorf("%s on an empty group returned a nil buffer", name)
		}
	}
}

func TestGroupValidate(t *testing.T) {
	t.Run("all members valid", func(t *testing.T) {
		group := model.MachineConfigurationGroup{
			GroupName: "Tools",
			Configs:   []model.IMachineConfiguration{fakeConfig{name: "a"}, fakeConfig{name: "b"}},
		}
		out, err := group.Validate(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got, want := out.String(), "validated a\nvalidated b\n"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("a failing member fails the group", func(t *testing.T) {
		group := model.MachineConfigurationGroup{
			GroupName: "Tools",
			Configs: []model.IMachineConfiguration{
				fakeConfig{name: "a", validateErr: errBoom},
				fakeConfig{name: "b"},
			},
		}
		out, err := group.Validate(context.Background())
		if !errors.Is(err, errBoom) {
			t.Fatalf("err = %v, want it to wrap errBoom", err)
		}
		if !strings.Contains(err.Error(), "Tools") {
			t.Errorf("err = %q, want it to name the group", err)
		}
		if !strings.Contains(out.String(), "validated b") {
			t.Errorf("output = %q; later members must still be validated", out)
		}
	})
}

func TestGroupInstallOnlyInstallsInvalidMembers(t *testing.T) {
	var calls []string
	group := model.MachineConfigurationGroup{
		GroupName: "Tools",
		Configs: []model.IMachineConfiguration{
			fakeConfig{name: "present", calls: &calls},
			fakeConfig{name: "missing", validateErr: errBoom, calls: &calls},
		},
	}

	out, err := group.Install(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []string{"present.validate", "missing.validate", "missing.install"}
	if strings.Join(calls, ",") != strings.Join(want, ",") {
		t.Errorf("calls = %v, want %v", calls, want)
	}
	for _, fragment := range []string{"validated present", "\tInstalling: missing\n", "installed missing"} {
		if !strings.Contains(out.String(), fragment) {
			t.Errorf("output = %q, want it to contain %q", out, fragment)
		}
	}
}

func TestGroupInstallReportsInstallFailures(t *testing.T) {
	group := model.MachineConfigurationGroup{
		GroupName: "Tools",
		Configs: []model.IMachineConfiguration{
			fakeConfig{name: "missing", validateErr: errors.New("absent"), installErr: errBoom},
		},
	}

	_, err := group.Install(context.Background())
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want it to wrap the install error", err)
	}
}

func TestGroupUninstallRunsInReverse(t *testing.T) {
	var calls []string
	group := model.MachineConfigurationGroup{
		GroupName: "Tools",
		Configs: []model.IMachineConfiguration{
			fakeConfig{name: "first", calls: &calls},
			fakeConfig{name: "second", uninstallErr: errBoom, calls: &calls},
		},
	}

	out, err := group.Uninstall(context.Background())
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want it to wrap the uninstall error", err)
	}

	want := []string{"second.uninstall", "first.uninstall"}
	if strings.Join(calls, ",") != strings.Join(want, ",") {
		t.Errorf("calls = %v, want %v", calls, want)
	}
	if !strings.Contains(out.String(), "\tUninstalling: second\nuninstalled second") {
		t.Errorf("output = %q, want the uninstall banner followed by member output", out)
	}
}

func TestWrapErrors(t *testing.T) {
	base := errors.New("base")
	first := errors.New("first")
	second := errors.New("second")

	if got := model.WrapErrors(base, nil); !errors.Is(got, base) || got.Error() != "base" {
		t.Errorf("WrapErrors with no errors = %v, want base unchanged", got)
	}

	err := model.WrapErrors(base, []error{first, second})
	if got, want := err.Error(), "second: first: base"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	for _, target := range []error{base, first, second} {
		if !errors.Is(err, target) {
			t.Errorf("errors.Is(err, %v) = false, want true", target)
		}
	}
}
