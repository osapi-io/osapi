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

package extensioncmd

// GenerateInput is the extension module to run the generators in.
type GenerateInput struct {
	Dir string `json:"dir" validate:"required" doc:"A directory of the extension module, such as the directory of its go.mod" default:"."`
}

// GenerateOutput is what the generators wrote, and the steps after it.
type GenerateOutput struct {
	_      struct{} `title:"Generate"`
	Module string   `                 json:"module"`
	Dir    string   `                 json:"dir"`
	// OSAPI is the osapi that the program of the generators linked: the
	// version that the module requires, or the directory of its replace.
	OSAPI string `json:"osapi" label:"osapi"`
	// Parts are the parts that the packages of the module register.
	Parts []Part `json:"parts"`
	// Generated is each gen package of the module after the run, or none
	// when no part has generated code, such as a reconciler.
	Generated []string `json:"generated" none:"nothing to generate"`
	Next      []Step   `json:"next"`
}

// Part is a part that the module registers: its kind and its name.
type Part struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// Step is a step after the run.
type Step struct {
	Step string `json:"step"`
}
