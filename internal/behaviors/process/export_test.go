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

package process

import (
	"context"
	"syscall"
)

// SetSend replaces the function that sends a signal. The examples signal no
// real process.
func SetSend(
	fn func(pid int, sig syscall.Signal) error,
) {
	send = fn
}

// ResetSend puts back what SetSend replaced.
func ResetSend() {
	send = origSend
}

// SendSignal is the function that sends a signal on this platform.
var SendSignal = sendSignal

// ExportEntries exposes entries, which a host cannot reach with a result
// that is not a process fact.
var ExportEntries = entries

// ExportGet is Get of a reader with no sources, which a PID out of range
// never reaches.
func ExportGet(
	ctx context.Context,
	pid int,
) (Entry, error) {
	return (&gohai{}).Get(ctx, pid)
}

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origSend = send
)
