// Copyright (c) 2026 John Dewey

// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:

// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.

// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

package privileged

import (
	"errors"

	"github.com/osapi-io/osapi/internal/behavior"
)

// kinds are the kinds of the error of a step that the broker gives back: a
// step runs in a process of its own, so the run of the step exits with the
// code of the kind, the broker names the kind in Response.Kind, and the
// client wraps the error of behavior again. Thus a refused input stays
// behavior.ErrInvalid through the broker, and the API answers it as one.
var kinds = []struct {
	name string
	exit int
	err  error
}{
	{"invalid", 3, behavior.ErrInvalid},
	{"not_found", 4, behavior.ErrNotFound},
	{"not_managed", 5, behavior.ErrNotManaged},
	{"not_installed", 6, behavior.ErrNotInstalled},
	{"unsupported", 7, behavior.ErrUnsupported},
}

// StepFailed is the error with which the run of a step that failed with err
// ends, after it printed err: its exit code is the code of the kind of err,
// or 1.
func StepFailed(
	err error,
) error {
	for _, k := range kinds {
		if errors.Is(err, k.err) {
			return stepExitError{code: k.exit}
		}
	}

	return stepExitError{code: 1}
}

// stepExitError is the end of the run of a step that failed, with its exit
// code.
type stepExitError struct {
	code int
}

// Error is the message of the end, which the standard error already says.
func (e stepExitError) Error() string {
	return "the step failed: its standard error says why"
}

// StepExitCode is the exit code of the run of the step. Its name is its
// own, so cli.ExitCode reads no other error's code, such as the ExitCode of
// a program that failed.
func (e stepExitError) StepExitCode() int {
	return e.code
}

// kindOfExit is the name of the kind of the exit code of a step, or "".
func kindOfExit(
	exit int,
) string {
	for _, k := range kinds {
		if k.exit == exit {
			return k.name
		}
	}

	return ""
}

// withKind is text as an error, which wraps the error of behavior of kind,
// when kind names one.
func withKind(
	text string,
	kind string,
) error {
	for _, k := range kinds {
		if k.name == kind {
			return kindError{text: text, kind: k.err}
		}
	}

	return errors.New(text)
}

// kindError is the text of the error of a step, which wraps the error of
// behavior of its kind.
type kindError struct {
	text string
	kind error
}

// Error is the text of the error.
func (e kindError) Error() string {
	return e.text
}

// Unwrap is the error of behavior of the kind.
func (e kindError) Unwrap() error {
	return e.kind
}
