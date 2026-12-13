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

package audittest

import (
	"encoding/json"
	"fmt"
	"strings"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/pattern"
)

// secretLine is a line of a secret that a check looks for: base64, hex or a
// JWT, with no space, of 16 characters or more. The BEGIN and END lines of a
// PEM block are not secret, and have spaces.
var secretLine = pattern.New(`^[A-Za-z0-9+/=_.-]{16,}$`)

// piece is the length of the parts of a secret line that Leaks looks for:
// any part of a line of twice its length, less one, holds one whole piece.
const piece = 16

// Leaks are the places where a part of secret is: a field of an entry, or
// an attribute of a span. Each piece of 16 characters of each line of the
// secret is looked for, so a part of 31 characters or more of a PEM key, or of
// a one-line key such as an nkey seed, is a leak. A secret with no line to
// look for is a leak too, because a check of it cannot fail.
//
//	s.Empty(audittest.Leaks(string(key), entries, spans.Ended()))
func Leaks(
	secret string,
	entries []audit.Entry,
	spans []sdktrace.ReadOnlySpan,
) []string {
	var pieces []string
	for _, l := range strings.Split(secret, "\n") {
		if l = strings.TrimSpace(l); !secretLine.MatchString(l) || strings.HasPrefix(l, "-") {
			continue
		}
		for i := 0; i+piece <= len(l); i += piece {
			pieces = append(pieces, l[i:i+piece])
		}
	}
	if len(pieces) == 0 {
		return []string{"the secret has no line to look for"}
	}
	var out []string
	for _, e := range entries {
		// An entry marshals with no error. A piece has no character that
		// JSON escapes.
		//nolint:errcheck // an entry always marshals
		b, _ := json.Marshal(e)
		if leaks(string(b), pieces) {
			out = append(out, fmt.Sprintf("the entry %s of %s", e.Action, e.Target))
		}
	}
	for _, sp := range spans {
		for _, a := range sp.Attributes() {
			if leaks(a.Value.String(), pieces) {
				out = append(out, fmt.Sprintf("the attribute %s of the span %s", a.Key, sp.Name()))
			}
		}
	}

	return out
}

// leaks reports whether one of pieces is in text.
func leaks(
	text string,
	pieces []string,
) bool {
	for _, p := range pieces {
		if strings.Contains(text, p) {
			return true
		}
	}

	return false
}
