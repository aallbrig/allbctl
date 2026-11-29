package model

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
)

// MachineConfigurationGroup is a named, ordered collection of configurations
// that is itself a configuration, so groups can be nested and reported on as
// one section.
type MachineConfigurationGroup struct {
	GroupName string
	Configs   []IMachineConfiguration
}

// Name returns the group's name.
func (m MachineConfigurationGroup) Name() string {
	return m.GroupName
}

// Validate validates every member and concatenates their output. It returns
// an error naming the group when any member is not in place, or when the
// group is empty.
func (m MachineConfigurationGroup) Validate(ctx context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	if len(m.Configs) == 0 {
		return out, m.emptyError()
	}

	var failed memberFailures
	for _, config := range m.Configs {
		validateOut, err := config.Validate(ctx)
		out.WriteString(validateOut.String() + "\n")
		failed.add(config, err)
	}

	return out, m.wrap(failed)
}

// Install installs every member that does not already validate. Members
// that validate are reported as-is and left untouched.
func (m MachineConfigurationGroup) Install(ctx context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	if len(m.Configs) == 0 {
		return out, m.emptyError()
	}

	var failed memberFailures
	for _, config := range m.Configs {
		validateOut, validateErr := config.Validate(ctx)
		if validateErr == nil {
			out.WriteString(validateOut.String())
			continue
		}

		fmt.Fprintf(out, "\tInstalling: %s\n", config.Name())
		installOut, err := config.Install(ctx)
		out.WriteString(installOut.String())
		failed.add(config, err)
	}

	return out, m.wrap(failed)
}

// Uninstall uninstalls every member in reverse order.
func (m MachineConfigurationGroup) Uninstall(ctx context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	if len(m.Configs) == 0 {
		return out, m.emptyError()
	}

	var failed memberFailures
	for _, config := range slices.Backward(m.Configs) {
		fmt.Fprintf(out, "\tUninstalling: %s\n", config.Name())

		uninstallOut, err := config.Uninstall(ctx)
		out.WriteString(uninstallOut.String())
		failed.add(config, err)
	}

	return out, m.wrap(failed)
}

func (m MachineConfigurationGroup) emptyError() error {
	return fmt.Errorf("%s No configuration for section", m.GroupName)
}

// wrap returns nil when no member failed, otherwise a *GroupError holding
// the members' errors wrapped around an error naming the group.
func (m MachineConfigurationGroup) wrap(failed memberFailures) error {
	if len(failed.errs) == 0 {
		return nil
	}
	return &GroupError{
		Group:    m.GroupName,
		Failures: failed.steps,
		err:      WrapErrors(errors.New(m.GroupName), failed.errs),
	}
}

// memberFailures collects the errors of a group's members twice: as
// returned (errs) and broken down to the individual steps (steps).
type memberFailures struct {
	errs  []error
	steps []StepFailure
}

func (f *memberFailures) add(config IMachineConfiguration, err error) {
	if err == nil {
		return
	}
	f.errs = append(f.errs, err)
	f.steps = append(f.steps, Failures(config.Name(), err)...)
}

// StepFailure names one configuration that failed, and why.
type StepFailure struct {
	// Step is the Name of the configuration that failed.
	Step string
	Err  error
}

// GroupError is the error a MachineConfigurationGroup returns when any of
// its members fail. Its message and errors.Is/As behaviour are those of the
// members' errors wrapped around the group name; Failures additionally says
// which member each error came from.
type GroupError struct {
	Group string
	// Failures lists the individual steps that failed. Nested groups are
	// flattened, so every entry is a leaf configuration.
	Failures []StepFailure
	err      error
}

func (e *GroupError) Error() string { return e.err.Error() }

// Unwrap exposes the members' errors to errors.Is and errors.As.
func (e *GroupError) Unwrap() error { return e.err }

// Failures breaks the error a configuration named step returned down to the
// individual steps that failed: a group's error becomes one entry per failed
// member, any other error is a single entry for step itself.
func Failures(step string, err error) []StepFailure {
	if err == nil {
		return nil
	}
	if group, ok := errors.AsType[*GroupError](err); ok {
		return group.Failures
	}
	return []StepFailure{{Step: step, Err: err}}
}

// WrapErrors wraps err with each of errs in turn, so the last element of
// errs ends up outermost: WrapErrors(base, [a, b]) reads "b: a: base".
// Every wrapped error stays reachable through errors.Is and errors.As.
func WrapErrors(err error, errs []error) error {
	for _, err2 := range errs {
		err = fmt.Errorf("%w: %w", err2, err)
	}
	return err
}
