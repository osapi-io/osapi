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

package sinkdsl

import (
	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/guide"
)

// ListInput is the input of list, which has none.
type ListInput struct{}

// ListOutput is each sink type.
type ListOutput struct {
	_     struct{}  `title:"Sink types"`
	Items []Summary `                   json:"items"`
}

// Summary is one sink type in the list.
type Summary struct {
	Name   string `json:"name"`
	Does   string `json:"does"`
	Source string `json:"source,omitempty" none:"built-in"`
}

// GetInput names a sink type.
type GetInput struct {
	Name string `json:"name" validate:"required" doc:"The sink type, from osapi dsl sink list"`
}

// GetOutput is one sink type, with each key of its config block.
type GetOutput struct {
	_      struct{} `title:"Sink type"`
	Name   string   `                  json:"name"`
	Does   string   `                  json:"does"`
	Source string   `                  json:"source,omitempty" none:"built-in"`
	Keys   []Key    `                  json:"keys"`
}

// Key is one key of the config block of a sink type, as the settings
// registry shows a key of the config.
type Key struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Default  any    `json:"default,omitempty"  none:"none"`
	Validate string `json:"validate,omitempty" none:"none"`
	Doc      string `json:"doc"`
}

// SpecInput is the input of spec get, which has none.
type SpecInput struct{}

// SpecOutput is each part of the DSL, by kind.
type SpecOutput struct {
	Kinds []guide.Section `json:"kinds" table:"sections"`
}

// ValidateInput is the input of validate, which has none.
type ValidateInput struct{}

// ValidateOutput is each problem of each sink type.
type ValidateOutput struct {
	_        struct{}       `title:"Validation"`
	Types    int            `                   json:"types"`
	Valid    bool           `                   json:"valid"`
	Problems []sink.Problem `                   json:"problems,omitempty"`
	Fixes    map[string]any `                   json:"fixes,omitempty"`
}
