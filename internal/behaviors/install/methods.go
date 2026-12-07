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

package install

import (
	"context"
)

// Update puts each component of in on the host as a service, and starts it.
func Update(
	ctx context.Context,
	p Provider,
	in UpdateInput,
) (Result, error) {
	return p.Install(ctx, in)
}

// Get is each step that update would take, and whether it would change the
// host: the dry run.
func Get(
	ctx context.Context,
	p Provider,
	in GetInput,
) (Result, error) {
	return p.Plan(ctx, in)
}

// Delete stops each component of in and removes it.
func Delete(
	ctx context.Context,
	p Provider,
	in DeleteInput,
) (Result, error) {
	return p.Uninstall(ctx, in)
}

// has is whether cs names c.
func has(
	cs []Component,
	c Component,
) bool {
	for _, x := range cs {
		if x == c {
			return true
		}
	}

	return false
}
