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

package behavior

import "github.com/osapi-io/osapi/internal/behavior"

// The causes of a failure that a provider returns, wrapped in an error that
// says which thing and where. The agent sends the cause with the answer, and
// the API answers each one with its own status, so nothing reads the
// sentence again.
var (
	// ErrUnsupported is an operation that the platform of the host does not
	// support. The method reports skipped, not failed.
	ErrUnsupported = behavior.ErrUnsupported
	// ErrNotFound is a thing that the request names and that is not on the
	// host, such as a user. The API answers 404.
	ErrNotFound = behavior.ErrNotFound
	// ErrNotManaged is a thing that is on the host, but that osapi did not
	// deploy, so osapi does not change or remove it. The API answers 409.
	ErrNotManaged = behavior.ErrNotManaged
	// ErrNotInstalled is a program that the operation needs and that is not
	// on the host. The API answers 409.
	ErrNotInstalled = behavior.ErrNotInstalled
	// ErrInvalid is an input that the host refuses, and that the validation
	// of the request cannot see, such as a path that is a directory. The API
	// answers 400.
	ErrInvalid = behavior.ErrInvalid
)
