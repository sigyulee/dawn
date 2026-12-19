package runhistory

import (
	"errors"
	"fmt"
)

type ReadFailureKind string

const (
	ReadFailureIO                ReadFailureKind = "io"
	ReadFailureInvalid           ReadFailureKind = "invalid"
	ReadFailureUnsupportedSchema ReadFailureKind = "unsupported_schema"
	ReadFailureTooLarge          ReadFailureKind = "too_large"
	ReadFailureUnsafe            ReadFailureKind = "unsafe"
)

type ReadFailure struct {
	Path    string          `json:"path"`
	Kind    ReadFailureKind `json:"kind"`
	Message string          `json:"message"`
}

type ReadError struct {
	Path string
	Kind ReadFailureKind
	Err  error
}

func (e *ReadError) Error() string {
	return fmt.Sprintf("read run record %q (%s): %s", neutralizeTerminalControls(e.Path), e.Kind, neutralizeTerminalControls(e.Err.Error()))
}

func (e *ReadError) Unwrap() error { return e.Err }

func readError(path string, kind ReadFailureKind, err error) error {
	return &ReadError{Path: path, Kind: kind, Err: err}
}

func failureFromError(path string, err error) ReadFailure {
	kind := ReadFailureInvalid
	message := err.Error()
	var typed *ReadError
	if errors.As(err, &typed) {
		kind = typed.Kind
		message = typed.Err.Error()
	}
	return ReadFailure{Path: path, Kind: kind, Message: message}
}
