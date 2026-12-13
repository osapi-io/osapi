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
	"time"
)

// SetWait sets how many times, and how often, a command asks again, and
// returns a function that puts them back.
func SetWait(
	tries int,
	every time.Duration,
) func() {
	oldTries, oldEvery := waitTries, waitEvery
	waitTries, waitEvery = tries, every

	return func() { waitTries, waitEvery = oldTries, oldEvery }
}

// SetLookupHost sets how a name of a host resolves, and returns a function
// that puts it back.
func SetLookupHost(
	fn func(ctx context.Context, host string) ([]string, error),
) func() {
	old := lookupHost
	lookupHost = fn

	return func() { lookupHost = old }
}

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
