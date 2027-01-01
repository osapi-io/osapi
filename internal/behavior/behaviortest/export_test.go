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

package behaviortest

import (
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
)

// ExportReport calls the mock reporter of a fake host, as the mock
// controller would for a call that the host has no answer for, and returns
// what it reported.
func ExportReport(
	fatal bool,
) []string {
	h := &fakeHost{}
	if fatal {
		h.Fatalf("Exec.%s", "Unknown")
	} else {
		h.Errorf("Exec.%s", "Unknown")
	}

	return h.undeclared
}

// SetSourceDir sets the directory Check reads Go files from.
func SetSourceDir(
	dir string,
) {
	sourceDir = dir
}

// ResetSourceDir puts back what SetSourceDir replaced.
func ResetSourceDir() {
	sourceDir = origSourceDir
}

// SetDecodeInput sets the decode of the input of an example.
func SetDecodeInput(
	fn func(data []byte, v any) error,
) {
	decodeInput = fn
}

// ResetDecodeInput puts back what SetDecodeInput replaced.
func ResetDecodeInput() {
	decodeInput = origDecodeInput
}

// SetPrivilegedCollectors sets the packages of the collectors of gohai that
// declare what they read that only root can read, and the error of their
// list.
func SetPrivilegedCollectors(
	packages []string,
	err error,
) {
	privilegedCollectors = func() ([]string, error) { return packages, err }
}

// ResetPrivilegedCollectors puts back what SetPrivilegedCollectors replaced.
func ResetPrivilegedCollectors() {
	privilegedCollectors = origPrivilegedCollectors
}

// ExportClock is the time the fake host's clock gives after a provider
// waits wait, and the time that the wait gives. No wait gives the zero
// time.
func ExportClock(
	wait time.Duration,
) (time.Time, time.Time) {
	h := newHost(&behavior.Behavior{Name: "clock"}, "linux")
	var fired time.Time
	if wait > 0 {
		fired = <-h.Wait(wait)
	}

	return h.Time(), fired
}

// ExportListenEcho opens the ICMP socket of the fake host.
var ExportListenEcho = listenEcho

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origSourceDir            = sourceDir
	origPrivilegedCollectors = privilegedCollectors
	origDecodeInput          = decodeInput
)
