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

// Package storefull tells a write that a NATS stream refused because it is
// at its max_bytes from each other error: a KV bucket or an Object Store
// that is full. It is apart from bus, so that each package that writes a
// store can import it, also one that bus reaches.
package storefull

import (
	"errors"
	"strings"

	"github.com/nats-io/nats.go/jetstream"
)

// codeStoreFailed is the JetStream error code of a write that the store of
// the stream refused, such as a write past its max_bytes. The nats.go
// jetstream package names no constant for it.
const codeStoreFailed jetstream.ErrorCode = 10077

// Is reports whether err is a write that a stream refused because it is at
// its max_bytes. A full bucket discards new writes, not old ones, so it
// stays full until something removes old messages.
func Is(
	err error,
) bool {
	if err == nil {
		return false
	}
	var apiErr *jetstream.APIError
	if errors.As(err, &apiErr) && apiErr.ErrorCode == codeStoreFailed {
		return true
	}

	return strings.Contains(err.Error(), "maximum bytes exceeded")
}
