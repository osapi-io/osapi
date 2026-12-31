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

// SetHostsNow sets the clock of the wait for the hosts and for the agents.
func SetHostsNow(
	now func() time.Time,
) {
	hostsNow = now
}

// ResetHostsNow puts back what SetHostsNow replaced.
func ResetHostsNow() {
	hostsNow = time.Now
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

// Wait, WaitHosts, WaitReady, Answered and ErrPin are wait, waitHosts,
// waitReady, answered and errPin, for a test.
var (
	Record    = record
	WithDir   = withDir
	Send      = send
	Wait      = wait
	WaitHosts = waitHosts
	WaitReady = waitReady
	Answered  = answered
	ErrPin    = errPin
)

// Quote is quote, the command line of words, for a test.
var Quote = quote

// Plan is plan, the plan of a rollout for the hosts of a spec, for a test.
var Plan = plan

// SameSpec is sameSpec, whether the JSON of a spec is a spec, for a test.
var SameSpec = sameSpec
