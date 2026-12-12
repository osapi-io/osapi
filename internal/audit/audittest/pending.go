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

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"

	"github.com/osapi-io/osapi/internal/audit"
)

// Pending are the entries in file, the pending file of an audit.Pending,
// as Send reads them.
func Pending(
	file string,
) ([]audit.Entry, error) {
	b, err := avfs.ReadFile(osfs.NewWithNoIdm(), file)
	if err != nil {
		return nil, err
	}
	var pending []struct {
		Entry audit.Entry `json:"entry"`
	}
	if err := json.Unmarshal(b, &pending); err != nil {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	entries := make([]audit.Entry, 0, len(pending))
	for _, p := range pending {
		entries = append(entries, p.Entry)
	}

	return entries, nil
}
