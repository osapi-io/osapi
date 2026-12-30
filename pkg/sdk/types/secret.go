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

package types

import "time"

// SecretMeta is what a vault tells about the key of a secret, without its
// value: a vault type gives it, and the controller reads it.
type SecretMeta struct {
	// Key is the name of the key in its vault, such as registry-token.
	Key string `json:"key" doc:"The name of the key in its vault." example:"registry-token"`
	// Version is 1 for the first value of the key, and one more for each
	// Put after it.
	Version uint64 `json:"version" doc:"1 for the first value of the key, and one more for each write after it." example:"3"`
	// Changed is when the last Put occurred.
	Changed time.Time `json:"changed" doc:"When the last write of the key occurred."`
	// By is who did the last Put, from the actor of its context. Empty when
	// it is not known.
	By string `json:"by,omitempty" doc:"Who did the last write of the key. Absent when it is not known." example:"ops@example.com"`
}
