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

package cluster

import (
	"context"
	"log/slog"
	"time"

	"github.com/osapi-io/osapi/internal/exec"
)

// SetWait sets how many times, and how often, a command asks again.
func SetWait(
	tries int,
	every time.Duration,
) {
	waitTries, waitEvery = tries, every
}

// ResetWait puts back what SetWait replaced.
func ResetWait() {
	waitTries, waitEvery = origWaitTries, origWaitEvery
}

// SetLookupHost sets how a name of a host resolves.
func SetLookupHost(
	fn func(ctx context.Context, host string) ([]string, error),
) {
	lookupHost = fn
}

// ResetLookupHost puts back what SetLookupHost replaced.
func ResetLookupHost() {
	lookupHost = origLookupHost
}

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origWaitTries  = waitTries
	origWaitEvery  = waitEvery
	origLookupHost = lookupHost
)

// Wait, Answered and ErrPin are wait, answered and errPin, for a test.
var (
	Wait     = wait
	Answered = answered
	ErrPin   = errPin
)

// CopyIn, CopyOut and MaxKeyFile are the scripts of the sign and the most
// bytes of a file that it reads, for a test.
var (
	CopyIn     = copyIn
	CopyOut    = copyOut
	MaxKeyFile = maxKeyFile
)

// Quote is quote, the command line of words, for a test.
var Quote = quote

// Local is the shell of this computer.
var Local = local

// NewLocal is the shell of this computer, with the logs of internal/exec
// in logger.
func NewLocal(
	logger *slog.Logger,
) Shell {
	return localShell{exec: exec.New(logger)}
}

// SetLocal sets the shell of this computer.
func SetLocal(
	sh Shell,
) {
	local = sh
}

// ResetLocal puts back the shell of this computer.
func ResetLocal() {
	local = defaultLocal
}
