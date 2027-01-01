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

// Package plan_test runs a plan of osapi-orchestrator with the typed steps
// that osapi extension generate writes in gen/step, against a fake API.
package plan_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/suite"

	"example.com/acme/gen/step"
	"example.com/acme/hello"
	"example.com/acme/hello/gen"

	"github.com/osapi-io/osapi-orchestrator/pkg/orchestrator"
)

type StepPublicTestSuite struct {
	suite.Suite
}

// sent is the request that the fake API got.
type sent struct {
	method, path, body string
}

func (s *StepPublicTestSuite) TestStep() {
	tests := []struct {
		name         string
		step         func(o *orchestrator.Orchestrator) *orchestrator.Step
		stepName     string
		answer       string
		validateFunc func(got sent, hosts []orchestrator.HostResult)
	}{
		{
			name: "when a plan runs the step of a read, it gets the row of each host",
			step: func(o *orchestrator.Orchestrator) *orchestrator.Step {
				return step.AcmeHelloGet(o, "_all", hello.GetInput{})
			},
			stepName: "get-acme.hello",
			answer:   `{"results":[{"hostname":"web-01","status":"ok","text":"hello\n"}]}`,
			validateFunc: func(got sent, hosts []orchestrator.HostResult) {
				s.Equal(sent{method: http.MethodGet, path: "/api/node/_all/acme.hello"}, got)
				s.Require().Len(hosts, 1)
				s.Equal("web-01", hosts[0].Hostname)
				var row gen.AcmeHelloEntry
				s.Require().NoError(hosts[0].Decode(&row))
				s.Require().NotNil(row.Text)
				s.Equal("hello\n", *row.Text)
			},
		},
		{
			name: "when a plan runs the step of a write, it sends the input as the body",
			step: func(o *orchestrator.Orchestrator) *orchestrator.Step {
				return step.AcmeHelloUpdate(o, "web-01", hello.UpdateInput{Text: "hi\n"})
			},
			stepName: "update-acme.hello",
			answer:   `{"results":[{"hostname":"web-01","status":"ok","changed":true}]}`,
			validateFunc: func(got sent, hosts []orchestrator.HostResult) {
				s.Equal(sent{
					method: http.MethodPut,
					path:   "/api/node/web-01/acme.hello",
					body:   `{"text":"hi\n"}`,
				}, got)
				s.Require().Len(hosts, 1)
				s.True(hosts[0].Changed)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got sent
			api := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, err := io.ReadAll(r.Body)
					s.NoError(err)
					got = sent{method: r.Method, path: r.URL.Path, body: string(body)}
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(tc.answer))
				}),
			)
			defer api.Close()
			o := orchestrator.New(api.URL, "token")
			tc.step(o)

			report, err := o.Run(context.Background())

			s.Require().NoError(err)
			tc.validateFunc(got, report.HostResults(tc.stepName))
		})
	}
}

func TestStepPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepPublicTestSuite))
}
