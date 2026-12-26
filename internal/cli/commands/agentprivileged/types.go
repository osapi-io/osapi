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

package agentprivileged

// NamesInput names the behaviors to enable or disable.
type NamesInput struct {
	Names []string `json:"name" validate:"required,min=1,dive,required" doc:"The behaviors, from osapi dsl behavior list"`
}

// ListInput is the input of list, which takes none.
type ListInput struct{}

// ListOutput is each behavior that the enabled list names or grants.
type ListOutput struct {
	_     struct{} `title:"Privileged"`
	Items []Item   `                   json:"items"          empty:"No behavior is enabled."`
	Next  string   `                   json:"next,omitempty"`
}

// Item is a behavior of the enabled list, or a behavior that an enabled
// behavior uses.
type Item struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled" doc:"Whether the enabled list names the behavior."`
	Granted bool   `json:"granted" doc:"Whether the root broker runs work for the behavior: it is enabled, or an enabled behavior uses it. A name of the list that this binary has no behavior for is not granted."`
}
