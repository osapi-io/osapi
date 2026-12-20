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

package process_test

import (
	"context"
	"errors"
	"testing"

	gohai "github.com/osapi-io/gohai/pkg/gohai/collectors/process"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/process"
)

type GohaiPublicTestSuite struct {
	suite.Suite
}

func (s *GohaiPublicTestSuite) TestEntries() {
	tests := []struct {
		name         string
		got          any
		err          error
		validateFunc func(got []process.Entry, err error)
	}{
		{
			name: "when the collector gives a process fact",
			got: &gohai.Info{Processes: []gohai.Process{
				{PID: 1, Name: "init", Owner: "root", CreationTime: 60},
			}},
			validateFunc: func(got []process.Entry, err error) {
				s.Require().NoError(err)
				s.Equal([]process.Entry{{
					PID:       1,
					Name:      "init",
					User:      "root",
					StartTime: "1970-01-01T00:01:00Z",
				}}, got)
			},
		},
		{
			name: "when the collector fails",
			err:  errors.New("denied"),
			validateFunc: func(got []process.Entry, err error) {
				s.EqualError(err, "list the processes: denied")
				s.Nil(got)
			},
		},
		{
			name: "when the result is not a process fact",
			got:  "process",
			validateFunc: func(got []process.Entry, err error) {
				s.EqualError(err, "list the processes: the result is string, not a process fact")
				s.Nil(got)
			},
		},
		{
			name: "when the collector gives no fact and no error",
			validateFunc: func(got []process.Entry, err error) {
				s.EqualError(err, "list the processes: the result is <nil>, not a process fact")
				s.Nil(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(process.ExportEntries(tc.got, tc.err))
		})
	}
}

func (s *GohaiPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		pid          int
		validateFunc func(got process.Entry, err error)
	}{
		{
			name: "when the PID is above the largest pid_t",
			pid:  4294967297,
			validateFunc: func(got process.Entry, err error) {
				s.NotErrorIs(err, behavior.ErrInvalid)
				s.EqualError(err, "process 4294967297: out of the range of a PID")
				s.Zero(got)
			},
		},
		{
			name: "when the PID is below 1",
			pid:  0,
			validateFunc: func(got process.Entry, err error) {
				s.NotErrorIs(err, behavior.ErrInvalid)
				s.Zero(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(process.ExportGet(context.Background(), tc.pid))
		})
	}
}

func TestGohaiPublicTestSuite(t *testing.T) {
	suite.Run(t, new(GohaiPublicTestSuite))
}
