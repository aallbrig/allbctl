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
	ctx := t.Context()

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
		out, err := group.Validate(t.Context())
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
		out, err := group.Validate(t.Context())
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

	out, err := group.Install(t.Context())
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

	_, err := group.Install(t.Context())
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

	out, err := group.Uninstall(t.Context())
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

func TestFailuresNamesTheStepsThatFailed(t *testing.T) {
	errOther := errors.New("other")
	nested := model.MachineConfigurationGroup{
		GroupName: "Outer",
		Configs: []model.IMachineConfiguration{
			fakeConfig{name: "fine"},
			fakeConfig{name: "broken", uninstallErr: errBoom},
			model.MachineConfigurationGroup{
				GroupName: "Inner",
				Configs:   []model.IMachineConfiguration{fakeConfig{name: "deep", uninstallErr: errOther}},
			},
		},
	}

	_, err := nested.Uninstall(t.Context())
	failures := model.Failures(nested.Name(), err)

	// Uninstall runs in reverse, so the nested member is reported first.
	if len(failures) != 2 {
		t.Fatalf("failures = %v, want the two failed leaf steps", failures)
	}
	if failures[0].Step != "deep" || !errors.Is(failures[0].Err, errOther) {
		t.Errorf("failures[0] = %+v, want step \"deep\" with its own error", failures[0])
	}
	if failures[1].Step != "broken" || !errors.Is(failures[1].Err, errBoom) {
		t.Errorf("failures[1] = %+v, want step \"broken\" with its own error", failures[1])
	}
	if errors.Is(failures[1].Err, errOther) {
		t.Error("a step's failure must not carry another step's error")
	}
	if !errors.Is(err, errBoom) || !errors.Is(err, errOther) {
		t.Errorf("group error %v must still wrap every member's error", err)
	}
}

func TestFailuresOfAPlainError(t *testing.T) {
	if got := model.Failures("step", nil); got != nil {
		t.Errorf("Failures(nil) = %v, want nil", got)
	}

	got := model.Failures("step", errBoom)
	if len(got) != 1 || got[0].Step != "step" || !errors.Is(got[0].Err, errBoom) {
		t.Errorf("Failures(plain error) = %v, want one entry for the step itself", got)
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
