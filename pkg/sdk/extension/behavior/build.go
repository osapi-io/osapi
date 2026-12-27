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

import (
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// Build is the provider of b on h, as the agent builds it: with the
// settings of b, after the providers of the behaviors that b requires,
// built on h too. It is nil when b has no provider on the platform of h.
func Build(
	b *Behavior,
	h Host,
) (any, error) {
	return host.Build(definition(b).Resolved(), h.internal())
}

// Provider is the provider of b on h, built as h gives it: the builder
// reads the settings and the required providers of h, and nothing is
// built for it. A test of a provider builds it so, with mocks of the
// providers that it requires. It is nil when b has no provider on the
// platform of h.
func Provider(
	b *Behavior,
	h Host,
) (any, error) {
	return definition(b).Resolved().Provider(behavior.PlatformName(h.Platform), h)
}
