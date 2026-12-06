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

package pending

// ListInput is list's input, which has no field.
type ListInput struct{}

// GetInput names the job whose pending change to read.
type GetInput struct {
	Job string `json:"job" validate:"required,uuid" doc:"The job that made the change"`
}

// Entry is a pending change in the list.
type Entry struct {
	Job         string `json:"job"          doc:"The job that made the change"`
	Behavior    string `json:"behavior"     doc:"The behavior that made the change, such as netplan"`
	Summary     string `json:"summary"      doc:"What the change does"`
	RescueAt    string `json:"rescue_at"    doc:"When the rescue rolls the change back unless the controller confirms it, in RFC 3339"`
	SecondsLeft int    `json:"seconds_left" doc:"Seconds until the rescue; 0 when it is due"`
}

// Detail is a pending change, and what its rescue does.
type Detail struct {
	Job         string   `json:"job"          doc:"The job that made the change"`
	Behavior    string   `json:"behavior"     doc:"The behavior that made the change, such as netplan"`
	Summary     string   `json:"summary"      doc:"What the change does"`
	Started     string   `json:"started"      doc:"When the change was made, in RFC 3339"`
	RescueAt    string   `json:"rescue_at"    doc:"When the rescue rolls the change back unless the controller confirms it, in RFC 3339"`
	SecondsLeft int      `json:"seconds_left" doc:"Seconds until the rescue; 0 when it is due"`
	Rescue      []string `json:"rescue"       doc:"What the rescue does, in order"`
}
