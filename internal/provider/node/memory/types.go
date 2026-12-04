// Copyright (c) 2024 John Dewey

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

package memory

import "context"

// Provider implements the methods to interact with various Mem components.
type Provider interface {
	// GetStats retrieves memory statistics of the system.
	GetStats(ctx context.Context) (*Result, error)
}

// Result holds memory information in bytes.
type Result struct {
	// Total memory in bytes
	Total uint64
	// Available memory in bytes (free + reclaimable)
	Available uint64
	// Free memory in bytes
	Free uint64
	// Cached memory in bytes
	Cached uint64
	// Changed indicates whether system state was modified.
	Changed bool `json:"changed"`
}

// Used is the memory in use: the total less what is available, which is
// the free memory and what the kernel can reclaim, such as the cache. It is
// what free(1) calls used. It is 0 when the host reports more available than
// total.
func (r Result) Used() uint64 {
	if r.Available > r.Total {
		return 0
	}

	return r.Total - r.Available
}
