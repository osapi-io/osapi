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
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type NoWaitPublicTestSuite struct {
	suite.Suite
}

func (suite *NoWaitPublicTestSuite) TearDownSubTest() {
	client.ResetWaitInterval()
}

func (suite *NoWaitPublicTestSuite) TestNoWait() {
	tests := []struct {
		name       string
		params     client.HostnameGetParams
		wantNoWait string
	}{
		{
			name:       "when a call has NoWait, it sends no_wait and gets the job",
			params:     client.HostnameGetParams{NoWait: true},
			wantNoWait: "true",
		},
		{
			name: "when a call has no NoWait, it sends no no_wait",
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					suite.Equal(tc.wantNoWait, r.URL.Query().Get("no_wait"))
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusAccepted)
					_, _ = w.Write([]byte(`{"job_id":"job-1","results":[]}`))
				}),
			)
			defer server.Close()
			c := client.New(server.URL, "test-token", client.WithLogger(slog.Default()))

			resp, err := c.Hostname.Get(context.Background(), "web-01", tc.params)

			suite.Require().NoError(err)
			suite.Equal("job-1", resp.Data.JobID)
			suite.Empty(resp.Data.Results)
		})
	}
}

func (suite *NoWaitPublicTestSuite) TestWait() {
	tests := []struct {
		name     string
		statuses []string
		code     int
		// timeout ends ctx while Wait waits for the next read, an hour away.
		timeout      time.Duration
		validateFunc func(resp *client.Response[client.JobDetailResponse], err error, reads int32)
	}{
		{
			name:     "when the job ends, it is the last read",
			statuses: []string{"submitted", "processing", "completed"},
			validateFunc: func(resp *client.Response[client.JobDetailResponse], err error, reads int32) {
				suite.Require().NoError(err)
				suite.Equal(types.JobStatusCompleted, resp.Data.Status)
				suite.Equal(int32(3), reads)
			},
		},
		{
			name: "when the job cannot be read, it is the error",
			code: http.StatusNotFound,
			validateFunc: func(resp *client.Response[client.JobDetailResponse], err error, _ int32) {
				suite.Nil(resp)
				var notFound *client.NotFoundError
				suite.ErrorAs(err, &notFound)
			},
		},
		{
			name:     "when ctx ends first, it is the error of ctx",
			statuses: []string{"processing"},
			timeout:  20 * time.Millisecond,
			validateFunc: func(resp *client.Response[client.JobDetailResponse], err error, _ int32) {
				suite.Nil(resp)
				suite.ErrorIs(err, context.DeadlineExceeded)
				suite.ErrorContains(err, "wait for job job-1")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			interval := time.Millisecond
			if tc.timeout > 0 {
				interval = time.Hour
			}
			client.SetWaitInterval(interval)
			var reads atomic.Int32
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					suite.Equal("/api/job/job-1", r.URL.Path)
					w.Header().Set("Content-Type", "application/json")
					if tc.code != 0 {
						w.WriteHeader(tc.code)
						_, _ = w.Write([]byte(`{"error":"job job-1: not found"}`))

						return
					}
					n := int(reads.Add(1)) - 1
					status := tc.statuses[min(n, len(tc.statuses)-1)]
					_, _ = w.Write([]byte(`{"id":"job-1","status":"` + status + `"}`))
				}),
			)
			defer server.Close()
			c := client.New(server.URL, "test-token", client.WithLogger(slog.Default()))
			ctx := context.Background()
			if tc.timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.timeout)
				defer cancel()
			}

			resp, err := c.Job.Wait(ctx, "job-1")

			tc.validateFunc(resp, err, reads.Load())
		})
	}
}

func TestNoWaitPublicTestSuite(t *testing.T) {
	suite.Run(t, new(NoWaitPublicTestSuite))
}
