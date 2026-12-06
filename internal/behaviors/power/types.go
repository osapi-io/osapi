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

package power

// Input is when the host goes down, and what its users read first.
type Input struct {
	Delay   int    `json:"delay,omitempty"   validate:"omitempty,min=0"   telemetry:"attr" doc:"Seconds before the host goes down. It rounds to whole minutes, at least one."`
	Message string `json:"message,omitempty" validate:"omitempty,max=255"                  doc:"A message to the logged-in users first, at most 255 bytes."`
}

// Result is what the host does.
type Result struct {
	Action  string `json:"action"  doc:"reboot or shutdown"`
	Delay   int    `json:"delay"   doc:"Seconds before the host goes down."`
	Changed bool   `json:"changed" doc:"Always true: each run changes the host."`
}
