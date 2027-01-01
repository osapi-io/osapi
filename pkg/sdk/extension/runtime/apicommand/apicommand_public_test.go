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

package apicommand_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	clicommand "github.com/osapi-io/osapi/internal/cli/command"
	endpointcommand "github.com/osapi-io/osapi/internal/controller/endpoint/command"
	"github.com/osapi-io/osapi/internal/controller/endpoint/command/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension/runtime/apicommand"
	"github.com/osapi-io/osapi/pkg/sdk/extension/runtime/endpoint"
)

type ApicommandPublicTestSuite struct {
	suite.Suite
}

type noteInput struct {
	Name  string `json:"name"  in:"path"`
	Limit int    `json:"limit" in:"query"`
}

type note struct {
	Name string `json:"name"`
}

func (s *ApicommandPublicTestSuite) TestRun() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a command runs a method, the request goes to its path",
			validateFunc: func() {
				caller := mocks.NewMockCaller(gomock.NewController(s.T()))
				caller.EXPECT().
					Send(gomock.Any(), http.MethodGet, "/api/rtnote/a?limit=3",
						gomock.Any(), gomock.Any()).
					Return(nil, errors.New("the API is down"))
				endpointcommand.Use(func() endpointcommand.Caller { return caller })
				var got error
				s.Require().NoError(clicommand.Attach(&cobra.Command{Use: "client"},
					clicommand.Deps{Error: func(err error) { got = err }}))
				cmd := &cobra.Command{}
				cmd.SetContext(context.Background())
				g := endpoint.Define("rtnote", "Notes", endpoint.Get[noteInput, note]("get"))

				apicommand.Run(cmd, g, "get", noteInput{Name: "a", Limit: 3})

				s.ErrorContains(got, "the API is down")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *ApicommandPublicTestSuite) TestRows() {
	tests := []struct {
		name         string
		answer       string
		validateFunc func(resp *client.Response[client.Collection[note]], err error)
	}{
		{
			name:   "when a step sends a method, it gets the row of each host",
			answer: `{"results":[{"name":"a"}]}`,
			validateFunc: func(resp *client.Response[client.Collection[note]], err error) {
				s.Require().NoError(err)
				s.Equal([]note{{Name: "a"}}, resp.Data.Results)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var path string
			api := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					path = r.URL.RequestURI()
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(tc.answer))
				}),
			)
			defer api.Close()
			g := endpoint.Define("rtrows", "Notes", endpoint.Get[noteInput, note]("get"))

			resp, err := apicommand.Rows[note](context.Background(), client.New(api.URL, "token"),
				g, "get", noteInput{Name: "a", Limit: 3})

			s.Equal("/api/rtrows/a?limit=3", path)
			tc.validateFunc(resp, err)
		})
	}
}

func TestApicommandPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ApicommandPublicTestSuite))
}
