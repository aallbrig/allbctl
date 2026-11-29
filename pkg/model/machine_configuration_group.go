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

	var errs []error
	for _, config := range m.Configs {
		validateOut, err := config.Validate(ctx)
		out.WriteString(validateOut.String() + "\n")

		if err != nil {
			errs = append(errs, err)
		}
	}

	return out, m.wrap(errs)
}

// Install installs every member that does not already validate. Members
// that validate are reported as-is and left untouched.
func (m MachineConfigurationGroup) Install(ctx context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	if len(m.Configs) == 0 {
		return out, m.emptyError()
	}

	var errs []error
	for _, config := range m.Configs {
		validateOut, validateErr := config.Validate(ctx)
		if validateErr == nil {
			out.WriteString(validateOut.String())
			continue
		}

		fmt.Fprintf(out, "\tInstalling: %s\n", config.Name())
		installOut, err := config.Install(ctx)
		out.WriteString(installOut.String())

		if err != nil {
			errs = append(errs, err)
		}
	}

	return out, m.wrap(errs)
}

// Uninstall uninstalls every member in reverse order.
func (m MachineConfigurationGroup) Uninstall(ctx context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	if len(m.Configs) == 0 {
		return out, m.emptyError()
	}

	var errs []error
	for _, config := range slices.Backward(m.Configs) {
		fmt.Fprintf(out, "\tUninstalling: %s\n", config.Name())

		uninstallOut, err := config.Uninstall(ctx)
		out.WriteString(uninstallOut.String())

		if err != nil {
			errs = append(errs, err)
		}
	}

	return out, m.wrap(errs)
}

func (m MachineConfigurationGroup) emptyError() error {
	return fmt.Errorf("%s No configuration for section", m.GroupName)
}

// wrap returns nil when errs is empty, otherwise the members' errors wrapped
// around an error naming the group.
func (m MachineConfigurationGroup) wrap(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	return WrapErrors(errors.New(m.GroupName), errs)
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
