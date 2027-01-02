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

package natsserver_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/natsserver"
)

type DefaultsPublicTestSuite struct {
	suite.Suite
}

func TestDefaultsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(DefaultsPublicTestSuite))
}

func (s *DefaultsPublicTestSuite) TestDefaults() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the limits of the streams and buckets fit a small disk",
			validateFunc: func() {
				d := natsserver.Defaults
				total := d.KV.MaxBytes + d.Audit.MaxBytes + d.Objects.MaxBytes
				// JetStream stores at most 75% of the free disk: 2 GiB fits
				// a host with 3 GB free.
				s.LessOrEqual(total, int64(2<<30))
			},
		},
		{
			name: "the jobs stream drops no queued job",
			validateFunc: func() {
				d := natsserver.Defaults.Stream
				// A count limit with discard old drops the job of a host
				// that did not fetch it yet.
				s.Zero(d.MaxMsgs)
				s.Equal("new", d.Discard)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc()
		})
	}
}
