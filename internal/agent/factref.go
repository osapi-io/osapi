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

package agent

import (
	"fmt"
	"strings"

	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ResolveFacts walks all string values in params and replaces @fact.X
// references with values from the agent's cached facts. Returns a new
// map with resolved values, or an error if any reference cannot be resolved.
func ResolveFacts(
	params map[string]any,
	fr *types.Facts,
	hostname string,
) (map[string]any, error) {
	if params == nil {
		return nil, nil
	}

	result := make(map[string]any, len(params))
	for k, v := range params {
		resolved, err := resolveValue(v, fr, hostname)
		if err != nil {
			return nil, err
		}
		result[k] = resolved
	}

	return result, nil
}

// resolveValue resolves @fact.X references in a single value.
func resolveValue(
	v any,
	fr *types.Facts,
	hostname string,
) (any, error) {
	switch val := v.(type) {
	case string:
		return resolveString(val, fr, hostname)
	case map[string]any:
		return ResolveFacts(val, fr, hostname)
	case []any:
		return resolveSlice(val, fr, hostname)
	default:
		return v, nil
	}
}

// resolveSlice resolves @fact.X references in each element of a slice.
func resolveSlice(
	s []any,
	fr *types.Facts,
	hostname string,
) ([]any, error) {
	result := make([]any, len(s))
	for i, v := range s {
		resolved, err := resolveValue(v, fr, hostname)
		if err != nil {
			return nil, err
		}
		result[i] = resolved
	}
	return result, nil
}

// resolveString replaces each @fact.X reference of s, in one pass: a value
// that it writes is not read again, so a fact whose value holds @fact. stays
// as its text.
func resolveString(
	s string,
	fr *types.Facts,
	hostname string,
) (string, error) {
	var out strings.Builder
	for {
		start := strings.Index(s, facts.Prefix)
		if start < 0 {
			out.WriteString(s)

			return out.String(), nil
		}
		key, end := facts.ReferenceAt(s, start)
		replacement, err := lookupFact(key, fr, hostname)
		if err != nil {
			return "", fmt.Errorf("unresolvable fact reference %q: %w", s[start:end], err)
		}
		out.WriteString(s[:start])
		out.WriteString(replacement)
		s = s[end:]
	}
}

// lookupFact resolves a fact key to its value, as .Fact of a template does.
func lookupFact(
	key string,
	f *types.Facts,
	hostname string,
) (string, error) {
	if f == nil {
		return "", fmt.Errorf("facts not available")
	}

	return facts.Resolve(key, f, hostname)
}
