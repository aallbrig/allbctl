// Package model defines the contracts shared by the bootstrap subsystem: a
// machine configuration that can be validated, installed and uninstalled,
// and the providers and groups that organise them.
package model

import (
	"bytes"
	"context"
)

// IMachineConfiguration is one piece of workstation state that allbctl
// knows how to inspect and manage (a directory, a tool, a dotfiles clone...).
//
// Every method returns a non-nil buffer holding human-readable output, even
// when it also returns an error. The context bounds any external command or
// network call the implementation makes.
type IMachineConfiguration interface {
	// Name is a short human-readable label for the configuration.
	Name() string
	// Validate reports whether the configuration is already in place. A
	// non-nil error means it is not (and Install may be able to fix it).
	Validate(ctx context.Context) (out *bytes.Buffer, err error)
	// Install puts the configuration in place. It must be idempotent.
	Install(ctx context.Context) (out *bytes.Buffer, err error)
	// Uninstall removes the configuration where that is safe to automate.
	Uninstall(ctx context.Context) (out *bytes.Buffer, err error)
}
