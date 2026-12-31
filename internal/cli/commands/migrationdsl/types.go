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

package migrationdsl

import (
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// ListInput is the input of list, which has none.
type ListInput struct{}

// ListOutput is each migration, in the order that the install runs them.
type ListOutput struct {
	_     struct{}  `title:"Migrations"`
	Items []Summary `                   json:"items"`
}

// Summary is one migration in the list.
type Summary struct {
	Number int    `json:"number"`
	Name   string `json:"name"`
	Module string `json:"module"`
	Since  string `json:"since"`
	Does   string `json:"does"`
}

// GetInput names a migration.
type GetInput struct {
	Name string `json:"name" validate:"required" doc:"The migration, from osapi dsl migration list"`
}

// GetOutput is one migration, with what it declares.
type GetOutput struct {
	_      struct{} `title:"Migration"`
	Number int      `                  json:"number"`
	Name   string   `                  json:"name"`
	Module string   `                  json:"module"`
	Since  string   `                  json:"since"`
	Does   string   `                  json:"does"`
	Source string   `                  json:"source,omitempty" none:"built-in"`
	Stops  []string `                  json:"stops"            none:"none"`
	Reads  []string `                  json:"reads"            none:"none"`
	Writes []string `                  json:"writes"           none:"none"`
}

// SpecInput is the input of spec get, which has none.
type SpecInput struct{}

// SpecOutput is each part of the DSL, by kind.
type SpecOutput struct {
	Kinds []guide.Section `json:"kinds" table:"sections"`
}

// ValidateInput is the input of validate, which has none.
type ValidateInput struct{}

// ValidateOutput is each problem of each migration.
type ValidateOutput struct {
	_          struct{}            `title:"Validation"`
	Migrations int                 `                   json:"migrations"`
	Retired    int                 `                   json:"retired"`
	Valid      bool                `                   json:"valid"`
	Problems   []migration.Problem `                   json:"problems,omitempty"`
	Fixes      map[string]any      `                   json:"fixes,omitempty"`
}
