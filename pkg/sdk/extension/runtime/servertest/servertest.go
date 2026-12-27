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

// Package servertest serves the generated routes of a group to their
// generated test, gen/api_public_test.go, with a job client that answers as
// each case says. It re-exports internal/behavior/dispatch/servertest, which
// an extension cannot import. It is a package of its own, so that a binary
// does not link the code of the tests.
//
// It is for generated code only. An author does not call it. It has no
// promise of compatibility, because an extension generates its code again
// with the osapi that it pins, and the SDK catalog does not list it.
package servertest

import "github.com/osapi-io/osapi/internal/behavior/dispatch/servertest"

// Harness serves the generated routes of a group to its tests.
type Harness = servertest.Harness

// Case is one request, and what the job client is asked and answers.
type Case = servertest.Case

// Request is the request of a Case.
type Request = servertest.Request

// The tokens that a Case sends.
const (
	Read    = servertest.Read
	Write   = servertest.Write
	NoToken = servertest.NoToken
	Lacking = servertest.Lacking
	Admin   = servertest.Admin
)

// ErrUnreachable is the error of a job client that cannot reach the agent.
var ErrUnreachable = servertest.ErrUnreachable

// The functions of the tests of the routes. Each is a variable that holds
// the function of osapi.
var (
	New       = servertest.New
	Query     = servertest.Query
	Modify    = servertest.Modify
	Completed = servertest.Completed
	Failed    = servertest.Failed
	Skipped   = servertest.Skipped
	TimedOut  = servertest.TimedOut
	NotFound  = servertest.NotFound
)
