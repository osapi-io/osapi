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

package cli

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/lmittmann/tint"
)

// errOut is where errors for a person are printed. Tests replace it.
var errOut io.Writer = os.Stderr

// jsonOutput is set by --json. Errors are then the JSON error document rather
// than styled text, so a program reading them sees no color or decoration.
var jsonOutput bool

// SetJSONOutput records whether --json is in effect.
func SetJSONOutput(
	enabled bool,
) {
	jsonOutput = enabled
}

// LogHandler is the handler that a process logs through, to w. With --json,
// each line is a JSON object. Else each line is the time, the level, the
// message and the attributes, with the level in color when color is true.
// Either way it logs at level or above; a *slog.LevelVar changes that while
// the process runs. The root gives it stderr; the docs generator gives it
// a buffer with color on, so a page shows the lines that a terminal shows.
func LogHandler(
	w io.Writer,
	level slog.Leveler,
	asJSON bool,
	color bool,
) slog.Handler {
	if asJSON {
		return slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})
	}

	return tint.NewTextHandler(w, &tint.Options{
		Level:      level,
		TimeFormat: time.Kitchen,
		NoColor:    !color,
	})
}

// FatalError is a failure before the command could run, such as a config
// file that does not load. Execute prints it with PrintFatal, and the
// process exits 1.
type FatalError struct {
	// Msg says what failed.
	Msg string
	// Err is the cause.
	Err error
	// Details name what the failure is about, such as the path of the file.
	Details []slog.Attr
}

// Error is Msg and the cause.
func (e *FatalError) Error() string {
	if e.Err == nil {
		return e.Msg
	}

	return e.Msg + ": " + e.Err.Error()
}

// Unwrap is the cause.
func (e *FatalError) Unwrap() error {
	return e.Err
}

// Fatal is the FatalError of msg and its cause err, with details.
func Fatal(
	msg string,
	err error,
	details ...slog.Attr,
) error {
	return &FatalError{Msg: msg, Err: err, Details: details}
}

// PrintFatal writes e: under --json the error document with ReasonFatal and
// the details, else a line for a person with each detail under it.
func PrintFatal(
	e *FatalError,
) {
	FlushKV()
	if jsonOutput {
		doc := ErrorDocument{Error: e.Error(), Reason: ReasonFatal}
		for _, a := range e.Details {
			if doc.Details == nil {
				doc.Details = map[string]string{}
			}
			doc.Details[a.Key] = a.Value.String()
		}
		WriteErrorJSON(errOut, doc)

		return
	}

	_, _ = fmt.Fprintln(errOut, Failure(errOut, e.Error()))
	for _, a := range e.Details {
		_, _ = fmt.Fprintln(errOut, Mute(errOut, fmt.Sprintf("  %s: %s", a.Key, a.Value)))
	}
}
