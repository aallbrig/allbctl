package model

import (
	"errors"
	"io/fs"
	"testing"
)

func TestExplain_SaysTheMessageAndKeepsTheCause(t *testing.T) {
	cause := &fs.PathError{Op: "stat", Path: "/home/dev/.ssh/id_rsa.pub", Err: fs.ErrNotExist}
	err := Explain("no public key at /home/dev/.ssh/id_rsa.pub", cause)

	if got, want := err.Error(), "no public key at /home/dev/.ssh/id_rsa.pub"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Error("the explained error no longer matches fs.ErrNotExist")
	}
	if pathErr, ok := errors.AsType[*fs.PathError](err); !ok || pathErr != cause {
		t.Error("the explained error no longer unwraps to its cause")
	}
}

func TestSystemReason(t *testing.T) {
	pathErr := &fs.PathError{Op: "stat", Path: "/home/dev/src", Err: fs.ErrPermission}
	if got, want := SystemReason(pathErr), "permission denied"; got != want {
		t.Errorf("SystemReason(path error) = %q, want %q", got, want)
	}
	if got, want := SystemReason(errors.New("disk on fire")), "disk on fire"; got != want {
		t.Errorf("SystemReason(plain error) = %q, want %q", got, want)
	}
}
