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
	"io"
	"os"
	"time"

	"golang.org/x/term"
)

// ExportStatusWeight exposes the private statusWeight function for testing.
func ExportStatusWeight(
	status string,
) int {
	return statusWeight(status)
}

// ExportResolveStatus exposes the private resolveStatus function for testing.
func ExportResolveStatus(
	r ResultRow,
) string {
	return resolveStatus(r)
}

// SetErrOut overrides where errors for a person are printed, for testing.
func SetErrOut(
	w io.Writer,
) {
	errOut = w
}

// ResetErrOut restores errOut to stderr and turns --json off.
func ResetErrOut() {
	errOut = os.Stderr
	jsonOutput = false
}

// SetPipe overrides how Capture makes its pipe, for testing.
func SetPipe(
	fn func() (*os.File, *os.File, error),
) {
	pipe = fn
}

// ResetPipe restores Capture's pipe.
func ResetPipe() {
	pipe = os.Pipe
}

// ResetTint forgets the last heading's tint, as before any heading prints.
func ResetTint() {
	currentTint = ""
}

// ExportRenderCell exposes renderCell for testing.
func ExportRenderCell(
	header string,
	cell string,
) string {
	return renderCell(header, cell)
}

// ExportNewLive is NewLive in the form board, lines or json, with a terminal
// of width and height for a board, and the clock now.
func ExportNewLive(
	w io.Writer,
	title string,
	form string,
	width int,
	height int,
	now func() time.Time,
) *Live {
	l := NewLive(w, title, form == "json")
	l.now = now
	if form == "board" {
		l.board(func() (int, int, error) { return width, height, nil })
	}

	return l
}

// SetTerminal makes each file a terminal of width and height, for testing.
func SetTerminal(
	width int,
	height int,
) {
	isTerminal = func(int) bool { return true }
	termSize = func(int) (int, int, error) { return width, height, nil }
}

// ResetTerminal restores the terminal of x/term.
func ResetTerminal() {
	isTerminal, termSize = term.IsTerminal, term.GetSize
}
