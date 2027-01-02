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

package snapshot

// SaveInput is the input of save.
type SaveInput struct {
	File string `json:"file" validate:"required" doc:"The file to write, with mode 0600. It holds the audit log and the admissions"`
}

// RestoreInput is the input of restore.
type RestoreInput struct {
	File string `json:"file" validate:"required" doc:"The file that osapi snapshot save wrote"`
}

// Output is a snapshot: its file, the release of osapi that saved it, and
// each store with the count of the messages that the run copied.
type Output struct {
	_       struct{} `title:"Snapshot"`
	File    string   `                 json:"file"`
	Release string   `                 json:"release" none:"not a release"`
	Stores  []Store  `                 json:"stores"`
}

// Store is a stream of NATS that holds a store of osapi: the audit stream,
// the stream of a KV bucket or of an Object Store bucket.
type Store struct {
	Name     string `json:"name"`
	Messages int    `json:"messages"`
}
