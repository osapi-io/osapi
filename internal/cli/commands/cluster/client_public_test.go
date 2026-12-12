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

package cluster_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

type ClientPublicTestSuite struct {
	suite.Suite
}

func TestClientPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ClientPublicTestSuite))
}

func (s *ClientPublicTestSuite) TearDownSubTest() {
	cluster.ResetWait()
}

func (s *ClientPublicTestSuite) TestWait() {
	errDown := errors.New("connection refused")
	refused := &client.APIError{StatusCode: 403, Message: "forbidden"}
	down := &client.APIError{StatusCode: 503, Message: "nats is down"}
	tests := []struct {
		name string
		// errs are the errors of each call of fn, then nil.
		errs   []error
		cancel bool
		want   error
		calls  int
	}{
		{
			name:  "when fn fails, then works, the wait ends with no error",
			errs:  []error{errDown},
			calls: 2,
		},
		{
			name:  "when the controller answers with a refusal, the wait ends at once",
			errs:  []error{cluster.Answered(refused)},
			want:  refused,
			calls: 1,
		},
		{
			name:  "when the controller answers 503, the wait asks again",
			errs:  []error{cluster.Answered(down)},
			calls: 2,
		},
		{
			name:  "when the controller shows another certificate, the wait ends at once",
			errs:  []error{cluster.Answered(cluster.ErrPin)},
			want:  cluster.ErrPin,
			calls: 1,
		},
		{
			name:  "when fn fails each time, the wait gives the last error",
			errs:  []error{errDown, errDown, errDown},
			want:  errDown,
			calls: 3,
		},
		{
			name:   "when the context ends, the wait ends with it",
			errs:   []error{errDown, errDown, errDown},
			cancel: true,
			want:   context.Canceled,
			calls:  1,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			cluster.SetWait(3, time.Millisecond)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			err := cluster.Wait(ctx, func() error {
				calls++
				if tc.cancel {
					cancel()
				}
				if calls <= len(tc.errs) {
					return tc.errs[calls-1]
				}

				return nil
			})
			s.ErrorIs(err, tc.want)
			s.Equal(tc.calls, calls)
		})
	}
}
