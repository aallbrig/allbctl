package model

import (
	"errors"
	"io/fs"
)

// ExplainedError says in plain words why a configuration is not in place
// while keeping the error that was found, so callers can still test for it
// with errors.Is and errors.As. `bootstrap status` prints the message next
// to the step's name: a raw "stat <path>: no such file or directory" there
// reads like a crash, and repeats a path the name already shows.
type ExplainedError struct {
	// Message is what the user reads.
	Message string
	// Cause is the error behind it.
	Cause error
}

// Explain returns cause described by message.
func Explain(message string, cause error) *ExplainedError {
	return &ExplainedError{Message: message, Cause: cause}
}

func (e *ExplainedError) Error() string { return e.Message }

// Unwrap returns the error that was explained.
func (e *ExplainedError) Unwrap() error { return e.Cause }

// SystemReason returns what the operating system said went wrong without
// the operation and the path it went wrong on: "permission denied" for
// "stat /home/dev/src: permission denied".
func SystemReason(err error) string {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return pathErr.Err.Error()
	}
	return err.Error()
}
