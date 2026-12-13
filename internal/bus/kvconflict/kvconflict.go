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

// Package kvconflict tells the conflict of a compare and swap on a key of a
// NATS KV bucket from each other error. It is apart from bus, so that each
// package that writes a bucket can import it, also one that bus reaches.
package kvconflict

import (
	"errors"

	"github.com/nats-io/nats.go/jetstream"
)

// Is reports whether err is the conflict of a compare and swap on a key: a
// create of a key that is there, or an update or a delete at a revision
// that is not the last one. nats.go gives jetstream.ErrKeyExists for the
// first and jetstream.ErrKeyRevisionMismatch for the second. A replicated
// bucket answers a revision conflict with error code 10164 in place of
// 10071, and then the error does not match ErrKeyExists.
func Is(
	err error,
) bool {
	return errors.Is(err, jetstream.ErrKeyExists) ||
		errors.Is(err, jetstream.ErrKeyRevisionMismatch)
}
