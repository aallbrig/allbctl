package model

import (
	"errors"
)

// ManualStepError is what Install returns when a configuration is not in
// place and allbctl cannot put it there: the tool to install is unknown to
// it, or the install needs privileges it must not ask for. Nothing was
// attempted, so nothing failed; the user has to do what Instruction says.
type ManualStepError struct {
	// Instruction says what to do, e.g. "run: sudo apt install -y gh".
	Instruction string
}

// NewManualStep returns a ManualStepError with the given instruction.
func NewManualStep(instruction string) *ManualStepError {
	return &ManualStepError{Instruction: instruction}
}

func (e *ManualStepError) Error() string {
	return "manual step required: " + e.Instruction
}

// ManualInstruction returns what the user has to do when err is, or wraps,
// a ManualStepError, and reports whether it is one.
func ManualInstruction(err error) (instruction string, isManual bool) {
	manual, isManual := errors.AsType[*ManualStepError](err)
	if !isManual {
		return "", false
	}
	return manual.Instruction, true
}

// IsManualStep reports whether err is, or wraps, a ManualStepError.
func IsManualStep(err error) bool {
	_, isManual := ManualInstruction(err)
	return isManual
}
