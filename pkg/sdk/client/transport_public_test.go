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

package client_test

import (
	"errors"
	"log/slog"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/client/mocks"
)

type TransportPublicTestSuite struct {
	suite.Suite
}

func (s *TransportPublicTestSuite) TestRoundTrip() {
	// answers makes the base transport answer with a redirect to location,
	// when it is not empty, then with a 200 to the request that it keeps in
	// got.
	answers := func(location string) func(*mocks.MockRoundTripper, **http.Request) {
		return func(base *mocks.MockRoundTripper, got **http.Request) {
			var calls []any
			if location != "" {
				calls = append(calls, base.EXPECT().RoundTrip(gomock.Any()).Return(&http.Response{
					StatusCode: http.StatusFound,
					Header:     http.Header{"Location": {location}},
					Body:       http.NoBody,
				}, nil))
			}
			calls = append(calls, base.EXPECT().RoundTrip(gomock.Any()).DoAndReturn(
				func(req *http.Request) (*http.Response, error) {
					*got = req

					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       http.NoBody,
						Request:    req,
					}, nil
				},
			))
			gomock.InOrder(calls...)
		}
	}

	tests := []struct {
		name string
		// url is the base URL, and the URL of the first request.
		url string
		// base sets the expectations of the base transport, which keeps
		// the request that it gets in got.
		base         func(base *mocks.MockRoundTripper, got **http.Request)
		validateFunc func(sent *http.Request, got *http.Request, resp *http.Response, err error)
	}{
		{
			name: "when base transport fails returns error",
			url:  "http://example.com/test",
			base: func(base *mocks.MockRoundTripper, _ **http.Request) {
				base.EXPECT().RoundTrip(gomock.Any()).Return(nil, errors.New("transport error"))
			},
			validateFunc: func(_ *http.Request, _ *http.Request, resp *http.Response, err error) {
				s.ErrorContains(err, "transport error")
				s.Nil(resp)
			},
		},
		{
			// A RoundTripper must not change the request that it is given,
			// so a caller that sends the same request again, or a retry,
			// sees it as it was.
			name: "when a request is sent the base gets the header and the caller's request has none",
			url:  "http://example.com/test",
			base: answers(""),
			validateFunc: func(sent *http.Request, got *http.Request, resp *http.Response, err error) {
				s.Require().NoError(err)
				_ = resp.Body.Close()
				s.Require().NotNil(got)
				s.Equal("Bearer test-token", got.Header.Get("Authorization"))
				s.Empty(sent.Header.Get("Authorization"))
			},
		},
		{
			name: "when a redirect goes to the same host it has the token",
			url:  "http://example.com/test",
			base: answers("/moved"),
			validateFunc: func(_ *http.Request, got *http.Request, resp *http.Response, err error) {
				s.Require().NoError(err)
				_ = resp.Body.Close()
				s.Require().NotNil(got)
				s.Equal("http://example.com/moved", got.URL.String())
				s.Equal("Bearer test-token", got.Header.Get("Authorization"))
			},
		},
		{
			name: "when a redirect names the same host in capitals it has the token",
			url:  "http://example.com/test",
			base: answers("http://EXAMPLE.com/moved"),
			validateFunc: func(_ *http.Request, got *http.Request, resp *http.Response, err error) {
				s.Require().NoError(err)
				_ = resp.Body.Close()
				s.Require().NotNil(got)
				s.Equal("http://EXAMPLE.com/moved", got.URL.String())
				s.Equal("Bearer test-token", got.Header.Get("Authorization"))
			},
		},
		{
			name: "when a redirect goes to a different host it has no token",
			url:  "http://example.com/test",
			base: answers("http://example.net/test"),
			validateFunc: func(_ *http.Request, got *http.Request, resp *http.Response, err error) {
				s.Require().NoError(err)
				_ = resp.Body.Close()
				s.Require().NotNil(got)
				s.Equal("http://example.net/test", got.URL.String())
				s.Empty(got.Header.Get("Authorization"))
			},
		},
		{
			name: "when a redirect goes to a different port it has no token",
			url:  "http://example.com/test",
			base: answers("http://example.com:8443/test"),
			validateFunc: func(_ *http.Request, got *http.Request, resp *http.Response, err error) {
				s.Require().NoError(err)
				_ = resp.Body.Close()
				s.Require().NotNil(got)
				s.Equal("http://example.com:8443/test", got.URL.String())
				s.Empty(got.Header.Get("Authorization"))
			},
		},
		{
			name: "when a redirect goes from https to http on the same host it has no token",
			url:  "https://example.com/test",
			base: answers("http://example.com/moved"),
			validateFunc: func(_ *http.Request, got *http.Request, resp *http.Response, err error) {
				s.Require().NoError(err)
				_ = resp.Body.Close()
				s.Require().NotNil(got)
				s.Equal("http://example.com/moved", got.URL.String())
				s.Empty(got.Header.Get("Authorization"))
			},
		},
		{
			name: "when a redirect goes from http to https on the same host it has the token",
			url:  "http://example.com/test",
			base: answers("https://example.com/moved"),
			validateFunc: func(_ *http.Request, got *http.Request, resp *http.Response, err error) {
				s.Require().NoError(err)
				_ = resp.Body.Close()
				s.Require().NotNil(got)
				s.Equal("https://example.com/moved", got.URL.String())
				s.Equal("Bearer test-token", got.Header.Get("Authorization"))
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var got *http.Request
			base := mocks.NewMockRoundTripper(gomock.NewController(s.T()))
			tt.base(base, &got)
			req, err := http.NewRequest(http.MethodGet, tt.url, nil)
			s.Require().NoError(err)
			transport := client.ExportNewAuthTransport(
				base,
				"Bearer test-token",
				req.URL,
				slog.Default(),
			)

			resp, err := (&http.Client{Transport: transport}).Do(req)

			tt.validateFunc(req, got, resp, err)
		})
	}
}

func TestTransportPublicTestSuite(t *testing.T) {
	suite.Run(t, new(TransportPublicTestSuite))
}
