// Copyright (c) 2027 John Dewey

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

package record_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/record"
)

type GuardPublicTestSuite struct {
	suite.Suite
}

func (s *GuardPublicTestSuite) TestTake() {
	// read is a record that a reader read: its sequence and its bytes.
	type read struct {
		sequence uint64
		data     string
	}
	tests := []struct {
		name         string
		before       []read
		take         read
		validateFunc func(error)
	}{
		{
			name:         "the first record of a key",
			take:         read{sequence: 5, data: "a"},
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:         "a higher sequence",
			before:       []read{{sequence: 5, data: "a"}},
			take:         read{sequence: 6, data: "b"},
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:         "the same record again",
			before:       []read{{sequence: 5, data: "a"}},
			take:         read{sequence: 5, data: "a"},
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:         "a lower sequence",
			before:       []read{{sequence: 5, data: "a"}, {sequence: 6, data: "b"}},
			take:         read{sequence: 5, data: "a"},
			validateFunc: func(err error) { s.ErrorIs(err, record.ErrReplay) },
		},
		{
			name:         "a different record with the same sequence",
			before:       []read{{sequence: 5, data: "a"}},
			take:         read{sequence: 5, data: "c"},
			validateFunc: func(err error) { s.ErrorIs(err, record.ErrReplay) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var g record.Guard
			for _, b := range tc.before {
				s.Require().NoError(g.Take("registry/agents.m1",
					&record.Record{Sequence: b.sequence}, []byte(b.data)))
			}
			// A different key has a sequence of its own.
			s.Require().NoError(g.Take("registry/agents.m2", &record.Record{Sequence: 1}, nil))
			tc.validateFunc(g.Take("registry/agents.m1",
				&record.Record{Sequence: tc.take.sequence}, []byte(tc.take.data)))
		})
	}
}

func TestGuardPublicTestSuite(t *testing.T) {
	suite.Run(t, new(GuardPublicTestSuite))
}
