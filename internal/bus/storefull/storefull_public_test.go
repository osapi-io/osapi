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

package storefull_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/bus/storefull"
)

type StoreFullPublicTestSuite struct {
	suite.Suite
}

func TestStoreFullPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StoreFullPublicTestSuite))
}

func (s *StoreFullPublicTestSuite) TestIs() {
	tests := []struct {
		name         string
		err          error
		validateFunc func(got bool)
	}{
		{
			name: "a write that the store refused with the code 10077 is full",
			err: fmt.Errorf("put: %w", &jetstream.APIError{
				Code: 503, ErrorCode: 10077, Description: "maximum bytes exceeded",
			}),
			validateFunc: func(got bool) { s.True(got) },
		},
		{
			name:         "a write with the text of a full store and no code is full",
			err:          errors.New("nats: maximum bytes exceeded"),
			validateFunc: func(got bool) { s.True(got) },
		},
		{
			name: "another API error is not full",
			err: &jetstream.APIError{
				Code: 400, ErrorCode: 10071, Description: "wrong last sequence",
			},
			validateFunc: func(got bool) { s.False(got) },
		},
		{
			name:         "another error is not full",
			err:          errors.New("nats: timeout"),
			validateFunc: func(got bool) { s.False(got) },
		},
		{
			name:         "no error is not full",
			validateFunc: func(got bool) { s.False(got) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(storefull.Is(tc.err))
		})
	}
}
