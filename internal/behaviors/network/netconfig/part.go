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

package netconfig

import (
	"fmt"
	"slices"

	"github.com/osapi-io/osapi/internal/behavior"
)

// Values are the parts of the config of an interface.
func (Part) Values() []Part {
	return []Part{PartConfig, PartDNS, PartRoutes}
}

// Valid reports whether p is one of the values.
func (p Part) Valid() bool {
	return slices.Contains(p.Values(), p)
}

// partOf is the one part that in sets. An input with no part, or with more
// than one, is invalid: each behavior writes only its own part.
func partOf(
	in UpdateInput,
) (Part, error) {
	parts := []Part{}
	if in.Config != nil {
		parts = append(parts, PartConfig)
	}
	if in.DNS != nil {
		parts = append(parts, PartDNS)
	}
	if len(in.Routes) > 0 {
		parts = append(parts, PartRoutes)
	}
	if len(parts) != 1 {
		return "", fmt.Errorf("%w: give exactly one part, config, dns or routes, not %d",
			behavior.ErrInvalid, len(parts))
	}

	return parts[0], nil
}
