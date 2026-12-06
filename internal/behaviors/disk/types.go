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

package disk

// GetInput is get's input, which has none.
type GetInput struct{}

// Entry is the usage of each local filesystem of the host.
type Entry struct {
	Disks []Disk `json:"disks" doc:"Each local filesystem"`
	// Warnings are the parts of the read that failed, when gohai read
	// the host in part.
	Warnings []string `json:"warnings,omitempty" doc:"The parts of the read that failed, when the host was read in part" none:"-"`
}

// Disk is one mounted filesystem and its usage, in bytes.
type Disk struct {
	Name  string `json:"name"  doc:"Where the filesystem is mounted"`
	Total int    `json:"total" doc:"The size of the filesystem in bytes" render:"bytes"`
	Used  int    `json:"used"  doc:"The bytes in use"                    render:"bytes"`
	Free  int    `json:"free"  doc:"The bytes free to use"               render:"bytes"`
}
