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

package file

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"

	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
)

// body is the body of an upload as the Object Store reads it. It counts and
// hashes the bytes, fails at the first byte over limit, and at the end
// fails in place of io.EOF when the body is empty or its SHA-256 is not
// want. Put stops at the error, before it writes the new object.
type body struct {
	r     io.Reader
	limit int64
	want  string
	n     int64
	sum   hash.Hash
	// err is why the body is not the file, which Read returned.
	err error
}

func newBody(
	r io.Reader,
	limit int64,
	want string,
) *body {
	return &body{r: r, limit: limit, want: want, sum: sha256.New()}
}

// Read reads at most one byte past the limit, so it finds a body over the
// limit without a read of the rest.
func (b *body) Read(
	p []byte,
) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	// room+1 is the one byte past the limit; it is added after the
	// compare, so a limit of the largest int64 does not overflow.
	if room := b.limit - b.n; int64(len(p)) > room {
		p = p[:room+1]
	}
	n, err := b.r.Read(p)
	b.n += int64(n)
	if b.n > b.limit {
		b.err = endpoint.Errorf(ErrBody, "the file is larger than %d bytes", b.limit)

		return 0, b.err
	}
	b.sum.Write(p[:n])
	if !errors.Is(err, io.EOF) {
		return n, err
	}
	got := hex.EncodeToString(b.sum.Sum(nil))
	switch {
	case b.n == 0:
		b.err = endpoint.Errorf(ErrBody, "the file is empty")
	case b.want != "" && got != b.want:
		b.err = endpoint.Errorf(ErrBody, "the SHA-256 of the file is %s, not %s", got, b.want)
	default:
		return n, err
	}

	return n, b.err
}
