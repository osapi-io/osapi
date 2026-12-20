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
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/client"
)

type ClusterUpdatePublicTestSuite struct {
	suite.Suite
}

func (suite *ClusterUpdatePublicTestSuite) TestUpdate() {
	tests := []struct {
		name         string
		handler      http.HandlerFunc
		serverURL    string
		file         io.Reader
		validateFunc func(*client.Response[client.ClusterUpdateResult], error)
	}{
		{
			name: "when the spec is written, it is the new revision",
			handler: func(w http.ResponseWriter, r *http.Request) {
				suite.Equal(http.MethodPut, r.Method)
				suite.Equal("/api/cluster", r.URL.Path)
				suite.Require().NoError(r.ParseMultipartForm(1 << 20))
				suite.Equal("3", r.FormValue("revision"))
				f, _, err := r.FormFile("file")
				suite.Require().NoError(err)
				data, err := io.ReadAll(f)
				suite.NoError(err)
				suite.Equal("version: 0.3.0\n", string(data))
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"revision":4}`))
			},
			validateFunc: func(resp *client.Response[client.ClusterUpdateResult], err error) {
				suite.Require().NoError(err)
				suite.Equal(4, resp.Data.Revision)
			},
		},
		{
			name: "when the spec changed after the read, it is a ConflictError",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"the Cluster spec changed after the read"}`))
			},
			validateFunc: func(resp *client.Response[client.ClusterUpdateResult], err error) {
				suite.Nil(resp)
				var target *client.ConflictError
				suite.Require().ErrorAs(err, &target)
			},
		},
		{
			name:      "when the HTTP call fails, it is the error",
			serverURL: "http://127.0.0.1:0",
			validateFunc: func(resp *client.Response[client.ClusterUpdateResult], err error) {
				suite.Nil(resp)
				suite.ErrorContains(err, "PUT /api/cluster")
			},
		},
		{
			name:      "when the file cannot be read, nothing is sent",
			serverURL: "http://127.0.0.1:0",
			file:      &errReader{err: errors.New("read failed")},
			validateFunc: func(resp *client.Response[client.ClusterUpdateResult], err error) {
				suite.Nil(resp)
				suite.ErrorContains(err, "read file: read failed")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			url := tc.serverURL
			if tc.handler != nil {
				server := httptest.NewServer(tc.handler)
				defer server.Close()
				url = server.URL
			}
			file := tc.file
			if file == nil {
				file = bytes.NewReader([]byte("version: 0.3.0\n"))
			}
			sut := client.New(url, "test-token", client.WithLogger(slog.Default()))

			tc.validateFunc(sut.Cluster.Update(context.Background(), 3, file))
		})
	}
}

func TestClusterUpdatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ClusterUpdatePublicTestSuite))
}
