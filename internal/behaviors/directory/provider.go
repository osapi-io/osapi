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

package directory

import "context"

// Dir is a directory as update asks for it: its mode in bits, with the
// setgid bit as 02000, and its owner and group by name, or empty to keep
// them.
type Dir struct {
	Path  string
	Mode  uint32
	Owner string
	Group string
}

// Provider is what each platform implements. mocks/ generates its double
// for the methods' tests.
type Provider interface {
	// Get is the directory at path; Exists is false when the host has none.
	Get(ctx context.Context, path string) (Entry, error)
	// Set makes d, or gives a directory there d's mode and owner, and
	// reports whether it changed one.
	Set(ctx context.Context, d Dir) (changed bool, err error)
	// Remove removes the directory at path, with what it holds when
	// recursive, and reports whether it was there.
	Remove(ctx context.Context, path string, recursive bool) (changed bool, err error)
}
