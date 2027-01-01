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

package privileged

import (
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/osapi-io/osapi/internal/pattern"
)

// maxResult is the most bytes of the JSON of the two streams of the result
// of a step that runs a command, such as docker exec. The step writes its
// result as JSON on the standard output of its unit, and the broker keeps
// MaxOutput bytes of the standard output and the standard error of the unit
// together: past them it stops the unit, and the step fails. The rest is
// room for the names of the fields, the exit code and the line of each
// stream that Fit cuts.
const maxResult = MaxOutput - 4<<10

// notKept is the last line of a stream that internal/exec cut, with the
// bytes that it did not keep.
var notKept = pattern.New(`\n\[(\d+) more bytes of output not kept\]\n$`)

// Fit keeps the standard output and the standard error of a command short
// enough that their JSON is at most maxResult bytes, so that the result of
// a step fits in the output of its unit. A stream gets half of it, and the
// room that the other does not use. A stream that Fit cuts ends with the
// line of internal/exec, which counts each byte that the command wrote and
// the result does not keep.
func Fit(
	stdout string,
	stderr string,
) (string, string) {
	out, errs := jsonLen(stdout), jsonLen(stderr)
	half := maxResult / 2
	switch {
	case out+errs <= maxResult:
	case out <= half:
		stderr = keep(stderr, maxResult-out)
	case errs <= half:
		stdout = keep(stdout, maxResult-errs)
	default:
		stdout, stderr = keep(stdout, half), keep(stderr, half)
	}

	return stdout, stderr
}

// keep is the start of s whose JSON, with the line of the bytes not kept,
// is at most room bytes.
func keep(
	s string,
	room int,
) string {
	dropped := 0
	// A count that does not parse is not the line of internal/exec: it is
	// output that the stream keeps.
	if m := notKept.FindStringSubmatchIndex(s); m != nil {
		if n, err := strconv.Atoi(s[m[2]:m[3]]); err == nil {
			dropped, s = n, s[:m[0]]
		}
	}
	// The line, its JSON and the quotes of the string.
	room -= 64
	n, used := 0, 0
	for n < len(s) {
		r, size := utf8.DecodeRuneInString(s[n:])
		if used+escaped(r, size) > room {
			break
		}
		used += escaped(r, size)
		n += size
	}

	return fmt.Sprintf("%s\n[%d more bytes of output not kept]\n", s[:n], dropped+len(s)-n)
}

// jsonLen is the most bytes of the JSON of s, with its quotes.
func jsonLen(
	s string,
) int {
	n := 2
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		n += escaped(r, size)
		i += size
	}

	return n
}

// escaped is the most bytes of the JSON of the rune r, which is size bytes
// of a string: encoding/json writes a quote, a backslash and a line break
// as two bytes, and a control character, <, >, &, U+2028, U+2029 and each
// byte that is not UTF-8 as six.
func escaped(
	r rune,
	size int,
) int {
	switch {
	case r == utf8.RuneError && size == 1, r < 0x20 && r != '\n' && r != '\r' && r != '\t',
		r == '<', r == '>', r == '&', r == '\u2028', r == '\u2029':
		return 6
	case r == '"', r == '\\', r == '\n', r == '\r', r == '\t':
		return 2
	default:
		return size
	}
}
