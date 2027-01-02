// Copyright (c) 2027 John Dewey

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

package record

import (
	"crypto/sha256"
)

// Take takes r, which a reader read as data at place, a bucket and a key. It
// is ErrReplay when the guard took a record with a higher sequence at place,
// or a different record with the same sequence. A second read of the record
// that the guard took last is not a replay.
func (g *Guard) Take(
	place string,
	r *Record,
	data []byte,
) error {
	sum := sha256.Sum256(data)
	g.mu.Lock()
	defer g.mu.Unlock()
	if last, ok := g.taken[place]; ok &&
		(r.Sequence < last.sequence || r.Sequence == last.sequence && sum != last.sum) {
		return ErrReplay
	}
	if g.taken == nil {
		g.taken = map[string]taken{}
	}
	g.taken[place] = taken{sequence: r.Sequence, sum: sum}

	return nil
}
