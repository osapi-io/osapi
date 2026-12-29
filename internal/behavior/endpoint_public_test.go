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
package behavior_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/validation"
)

type EndpointPublicTestSuite struct {
	suite.Suite
}

// TearDownSubTest removes the agent lister that a row registered.
func (s *EndpointPublicTestSuite) TearDownSubTest() {
	validation.RegisterTargetValidator(nil)
}

func (s *EndpointPublicTestSuite) TestRegisterGroup() {
	tests := []struct {
		name     string
		behavior string
		register bool
	}{
		{name: "a behavior with no group has none", behavior: "unregistered"},
		{
			name:     "a registered group is the group of its behavior",
			behavior: "registered",
			register: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := behavior.Define(tc.behavior, "x")
			g := endpoint.Define(tc.behavior, "x")
			if !tc.register {
				s.Nil(behavior.GroupOf(b))

				return
			}
			behavior.RegisterGroup(tc.behavior, g)
			s.Same(g, behavior.GroupOf(b))
		})
	}
}

// getRequest and updateRequest are the requests of the group of the
// behavior methodof, which runs only on debian.
type (
	getRequest struct {
		Hostname string `validate:"valid_target"`
	}
	updateRequest struct{ Hostname string }
	otherRequest  struct {
		Hostname string `validate:"valid_target"`
	}
)

// registerMethodOf registers the behavior methodof and its group.
func registerMethodOf() *behavior.Behavior {
	b := behavior.Register(behavior.Define("methodof", "x",
		behavior.Node, onDebian,
		behavior.Read("get", get).Describe("Get"),
		behavior.Write("update", set).Describe("Set"),
	))
	behavior.RegisterGroup("methodof", endpoint.Define("methodof", "x",
		endpoint.Get[getRequest, entry]("get"),
		endpoint.Put[updateRequest, result]("update"),
	))

	return b
}

func (s *EndpointPublicTestSuite) TestMethodOf() {
	b := registerMethodOf()
	tests := []struct {
		name   string
		in     reflect.Type
		method string
	}{
		{
			name: "when the type is the request of a read, it is that method",
			in:   reflect.TypeFor[getRequest](), method: "get",
		},
		{
			name: "when the type is the request of a write, it is that method",
			in:   reflect.TypeFor[updateRequest](), method: "update",
		},
		{
			name: "when the type is the request of no method, it is none",
			in:   reflect.TypeFor[otherRequest](),
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			gotB, gotM := behavior.MethodOf(tc.in)
			if tc.method == "" {
				s.Nil(gotB)
				s.Nil(gotM)

				return
			}
			s.Same(b, gotB)
			s.Equal(tc.method, gotM.Name)
		})
	}
}

// TestMethodRuns checks the method that package behavior gives the rule
// valid_target for a job to _any: methodof get runs only on debian.
func (s *EndpointPublicTestSuite) TestMethodRuns() {
	registerMethodOf()
	tests := []struct {
		name     string
		in       any
		platform string
		want     string
	}{
		{
			name: "when the one ready agent is on a platform of the method, the job goes",
			in:   getRequest{Hostname: "_any"}, platform: "debian",
		},
		{
			name: "when the one ready agent is on a different platform, it is refused",
			in:   getRequest{Hostname: "_any"}, platform: "darwin",
			want: "Hostname: no ready agent runs methodof · get: 1 agent is on darwin, " +
				"where the method does not run (rule valid_target)",
		},
		{
			name: "when the request is of no method, the job goes",
			in:   otherRequest{Hostname: "_any"}, platform: "darwin",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			validation.RegisterTargetValidator(
				func(context.Context) ([]validation.AgentTarget, error) {
					return []validation.AgentTarget{
						{Hostname: "web-01", State: "Ready", Platform: tc.platform},
					}, nil
				},
			)

			got, ok := validation.Struct(context.Background(), tc.in)

			s.Equal(tc.want, got)
			s.Equal(tc.want == "", ok)
		})
	}
}

func TestEndpointPublicTestSuite(t *testing.T) {
	suite.Run(t, new(EndpointPublicTestSuite))
}
