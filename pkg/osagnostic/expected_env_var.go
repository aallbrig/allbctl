package osagnostic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/fatih/color"
)

// ErrEnvVarMissing is returned by ExpectedEnvVar.Validate when the variable
// is not set.
var ErrEnvVarMissing = errors.New("envvar does not exist")

// EnvVarInstall is called to set up a missing environment variable.
type EnvVarInstall func() error

// EnvVarUninstall is called to remove an environment variable that is set.
type EnvVarUninstall func() error

// ExpectedEnvVar is an environment variable that should be set. allbctl
// cannot change its parent shell's environment, so installing and
// uninstalling are delegated to the supplied callbacks.
type ExpectedEnvVar struct {
	Key         string
	OnInstall   EnvVarInstall
	OnUninstall EnvVarUninstall
}

// Name returns a label that includes the variable name.
func (e ExpectedEnvVar) Name() string {
	return "Envvar " + e.Key
}

// Validate reports whether the variable is set (an empty value counts).
func (e ExpectedEnvVar) Validate(_ context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	var err error

	if e.isSet() {
		paint(out, color.FgGreen, "PRESENT")
	} else {
		paint(out, color.FgRed, "MISSING")
		err = ErrEnvVarMissing
	}
	fmt.Fprintf(out, " %s", e.Name())

	return out, err
}

// Install runs OnInstall when the variable is not set.
func (e ExpectedEnvVar) Install(_ context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	if e.isSet() {
		return out, nil
	}
	if e.OnInstall != nil {
		return out, e.OnInstall()
	}

	return out, fmt.Errorf("no install lambda defined for envvar %s", e.Key)
}

// Uninstall runs OnUninstall when the variable is set. There is nothing to
// do when it is already absent.
func (e ExpectedEnvVar) Uninstall(_ context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	if !e.isSet() {
		return out, nil
	}
	if e.OnUninstall != nil {
		return out, e.OnUninstall()
	}

	return out, fmt.Errorf("no uninstall lambda defined for envvar %s", e.Key)
}

func (e ExpectedEnvVar) isSet() bool {
	_, exists := os.LookupEnv(e.Key)
	return exists
}
