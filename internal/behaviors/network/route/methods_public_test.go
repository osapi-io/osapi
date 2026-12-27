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

package route_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/network/route"
	"github.com/osapi-io/osapi/internal/behaviors/network/route/mocks"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// MethodsPublicTestSuite covers what no example can: a rescue delay out of
// range in a call that skipped the rule of the API.
type MethodsPublicTestSuite struct {
	suite.Suite

	mock *mocks.MockProvider
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.mock = mocks.NewMockProvider(gomock.NewController(s.T()))
}

// withDelay is a route with the rescue delay after.
func withDelay(
	after string,
) route.Route {
	return route.Route{
		Name: "osapi0", Destination: "203.0.113.0/24", Via: "198.51.100.1", RescueAfter: after,
	}
}

func (s *MethodsPublicTestSuite) TestCreate() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when no rule checked an out-of-range rescue delay, the method fails",
			validateFunc: func() {
				_, err := route.Create(
					context.Background(),
					s.mock,
					route.CreateInput(withDelay("5s")),
				)
				s.ErrorIs(err, rescue.ErrDelay)
				// The rule rescue_after refuses the input, not the method.
				s.NotErrorIs(err, behavior.ErrInvalid)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodsPublicTestSuite) TestUpdate() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when no rule checked an out-of-range rescue delay, the method fails",
			validateFunc: func() {
				_, err := route.Update(
					context.Background(),
					s.mock,
					route.UpdateInput(withDelay("11m")),
				)
				s.ErrorIs(err, rescue.ErrDelay)
				// The rule rescue_after refuses the input, not the method.
				s.NotErrorIs(err, behavior.ErrInvalid)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodsPublicTestSuite) TestDelete() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when no rule checked an out-of-range rescue delay, the method fails",
			validateFunc: func() {
				_, err := route.Delete(
					context.Background(),
					s.mock,
					route.DeleteInput{
						Name:        "osapi0",
						Destination: "203.0.113.0/24",
						RescueAfter: "soon",
					},
				)
				s.ErrorIs(err, rescue.ErrDelay)
				// The rule rescue_after refuses the input, not the method.
				s.NotErrorIs(err, behavior.ErrInvalid)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestMethodsPublicTestSuite(t *testing.T) { suite.Run(t, new(MethodsPublicTestSuite)) }
