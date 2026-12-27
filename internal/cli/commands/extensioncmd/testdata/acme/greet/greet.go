// Package greet is the endpoint group acmegreet of the controller.
package greet

import (
	"context"

	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Group is the definition of acme.greet.
var Group = endpoint.Register(endpoint.Define(
	"acmegreet", "The greetings of the controller",
	endpoint.Area(types.AreaFleet),
	endpoint.Uses[Deps](),
	endpoint.Get[ListInput, List]("list").
		Handle(Get).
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
