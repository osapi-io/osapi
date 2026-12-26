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

package hostname_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behavior/dispatch/servertest"
	"github.com/osapi-io/osapi/internal/behaviors/hostname"
	"github.com/osapi-io/osapi/internal/behaviors/hostname/gen"
	"github.com/osapi-io/osapi/internal/validation"
)

type BehaviorPublicTestSuite struct {
	suite.Suite
}

func (s *BehaviorPublicTestSuite) TestBehavior() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the behavior is registered and valid",
			validateFunc: func() {
				s.Same(hostname.Behavior, behavior.Lookup("hostname"))
				s.Empty(behavior.ValidateBehavior(hostname.Behavior))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestHeldName sends a request whose name a different machine has through the
// route: the rule of the field refuses it, and there is no job.
func (s *BehaviorPublicTestSuite) TestHeldName() {
	validation.RegisterHostnameValidator(
		func(_ context.Context, target string, name string) (string, error) {
			if name == "web-02" && target == "server1" {
				return "web-02 is a name of machine m-2", nil
			}

			return "", nil
		},
	)
	defer validation.RegisterHostnameValidator(nil)
	update := func(target string, name string) servertest.Request {
		return servertest.Request{
			Method: http.MethodPut,
			Path:   "/api/node/" + target + "/hostname",
			Body:   `{"name":"` + name + `"}`,
		}
	}

	servertest.New(s.T(), "internal/behaviors/hostname/gen/api.yaml", gen.Routes).
		Run(s.T(), []servertest.Case{
			{
				Name:     "when a different machine has the name, it is a 400 and no job",
				Request:  update("server1", "web-02"),
				Token:    servertest.Admin,
				WantCode: http.StatusBadRequest,
			},
			{
				Name:    "when the target has the name, the job is sent",
				Request: update("server2", "web-02"),
				Token:   servertest.Admin,
				Job: servertest.Modify(
					"server2",
					"hostname.update",
					hostname.UpdateInput{Name: "web-02"},
					servertest.Completed("server2", `{"name":"web-02","changed":false}`),
				),
				WantCode: http.StatusOK,
			},
		})
}

// TestExamples runs every example and refusal on a fake host with each
// platform's provider, through the methods, and checks what each changes.
func (s *BehaviorPublicTestSuite) TestExamples() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "each example holds on each platform",
			validateFunc: func() {
				behaviortest.Check(s.T(), hostname.Behavior)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestBehaviorPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BehaviorPublicTestSuite))
}
