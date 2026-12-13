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

package kvconflict_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/bus/kvconflict"
)

type KVConflictPublicTestSuite struct {
	suite.Suite
}

func TestKVConflictPublicTestSuite(t *testing.T) {
	suite.Run(t, new(KVConflictPublicTestSuite))
}

// apiErr is the API error of a wrong last sequence, as the server sends
// it: 10071 from a bucket with one replica, and 10164 from a replicated
// bucket while another write of the key is in progress.
func apiErr(
	code jetstream.ErrorCode,
) error {
	return &jetstream.APIError{Code: 400, ErrorCode: code, Description: "wrong last sequence"}
}

func (s *KVConflictPublicTestSuite) TestIs() {
	tests := []struct {
		name         string
		err          error
		validateFunc func(got bool)
	}{
		{
			name:         "a create of a key that is there is a conflict",
			err:          fmt.Errorf("%w: key exists", apiErr(10071)),
			validateFunc: func(got bool) { s.True(got) },
		},
		{
			name:         "a create of a key that is there, on a replicated bucket, is a conflict",
			err:          fmt.Errorf("%w: %w", apiErr(10164), jetstream.ErrKeyExists),
			validateFunc: func(got bool) { s.True(got) },
		},
		{
			name: "an update at a revision that is not the last one is a conflict",
			err: fmt.Errorf("%w: %w", apiErr(10071),
				jetstream.ErrKeyRevisionMismatch),
			validateFunc: func(got bool) { s.True(got) },
		},
		{
			// ErrKeyExists matches by the code 10071: this error does
			// not match it.
			name: "an update at a revision that is not the last one, on a replicated bucket, is a conflict",
			err: fmt.Errorf("%w: %w", apiErr(10164),
				jetstream.ErrKeyRevisionMismatch),
			validateFunc: func(got bool) { s.True(got) },
		},
		{
			name:         "a key that is not there is not a conflict",
			err:          jetstream.ErrKeyNotFound,
			validateFunc: func(got bool) { s.False(got) },
		},
		{
			name:         "another error is not a conflict",
			err:          errors.New("nats: timeout"),
			validateFunc: func(got bool) { s.False(got) },
		},
		{
			name:         "no error is not a conflict",
			validateFunc: func(got bool) { s.False(got) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(kvconflict.Is(tc.err))
		})
	}
}
