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

// Package greet is the endpoint group acme.greet of the controller.
package greet

import (
	"context"

	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Group is the definition of acme.greet.
var Group = endpoint.Register(endpoint.Define(
	"acme.greet", "The greetings of the controller",
	endpoint.Area(types.AreaFleet),
	endpoint.Uses[Deps](),
	endpoint.Get[ListInput, List]("list").
		Handle(Get).
		// A test sends a request to it with no token.
		Public().
		Describe("List the greetings").
		Example(""),
))

// Deps is what the handlers use.
type Deps struct{}

// ListInput is the input of list.
type ListInput struct{}

// List is the greetings.
type List struct {
	_ struct{} `schema:"AcmeGreetList"`

	Items []string `json:"items" doc:"The greetings."`
}

// Get lists the greetings.
func Get(
	_ context.Context,
	_ Deps,
	_ ListInput,
) (List, error) {
	return List{Items: []string{"hello"}}, nil
}
