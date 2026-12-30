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

package reconcilerdsl

import (
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/reconciler"
)

// ListInput is the input of list, which has none.
type ListInput struct{}

// ListOutput is each reconciler.
type ListOutput struct {
	_     struct{}  `title:"Reconcilers"`
	Items []Summary `                    json:"items"`
}

// Summary is one reconciler in the list.
type Summary struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Process string   `json:"process"`
	Mode    string   `json:"mode"`
	Sources []string `json:"sources"`
	Source  string   `json:"source,omitempty" none:"built-in"`
}

// GetInput names a reconciler.
type GetInput struct {
	Name string `json:"name" validate:"required" doc:"The reconciler, from osapi dsl reconciler list"`
}

// GetOutput is one reconciler.
type GetOutput struct {
	_         struct{} `title:"Reconciler"`
	Name      string   `                   json:"name"`
	Does      string   `                   json:"does"`
	Kind      string   `                   json:"kind"`
	Process   string   `                   json:"process"`
	Mode      string   `                   json:"mode"`
	Workers   string   `                   json:"workers"`
	Resync    string   `                   json:"resync"`
	Deadline  string   `                   json:"deadline,omitempty" none:"none"`
	NoPause   bool     `                   json:"no_pause"`
	Sources   []string `                   json:"sources"`
	Allows    []string `                   json:"allows"             none:"none"`
	Audits    []string `                   json:"audits"             none:"none"`
	NoAudit   string   `                   json:"no_audit,omitempty"`
	Principal string   `                   json:"principal"`
}

// CreateInput is the name and what the reconciler to create does.
type CreateInput struct {
	Name        string `json:"name"        validate:"required" doc:"The reconciler's name: its package and its name in osapi client reconciler"`
	Description string `json:"description" validate:"required" doc:"What the reconciler does, in one sentence"`
}

// CreateOutput is the files that create wrote, and the steps after it.
type CreateOutput struct {
	_     struct{} `title:"Reconciler"`
	Name  string   `                   json:"name"`
	Files []File   `                   json:"files"`
	Next  []Step   `                   json:"next"`
}

// File is a file that create wrote.
type File struct {
	Path string `json:"path"`
}

// Step is a command to run after create.
type Step struct {
	Command string `json:"command"`
}

// SpecInput is the input of spec get, which has none.
type SpecInput struct{}

// SpecOutput is each part of the DSL, by kind.
type SpecOutput struct {
	Kinds []guide.Section `json:"kinds" table:"sections"`
}

// ValidateInput is the input of validate, which has none.
type ValidateInput struct{}

// ValidateOutput is each problem of each reconciler.
type ValidateOutput struct {
	_           struct{}             `title:"Validation"`
	Reconcilers int                  `                   json:"reconcilers"`
	Valid       bool                 `                   json:"valid"`
	Problems    []reconciler.Problem `                   json:"problems,omitempty"`
	Fixes       map[string]any       `                   json:"fixes,omitempty"`
}
