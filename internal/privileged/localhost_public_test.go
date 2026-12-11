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

package privileged_test

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/privileged"
)

// LocalHostPublicTestSuite holds that osapi install runs each privileged
// step in its own process. A host with no Escalator refused each one, such
// as group create, before a broker existed (osapi-io/osapi#2043).
type LocalHostPublicTestSuite struct {
	suite.Suite
}

func TestLocalHostPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(LocalHostPublicTestSuite))
}

func (s *LocalHostPublicTestSuite) TestLocalHost() {
	log := slog.New(slog.DiscardHandler)

	tests := []struct {
		name         string
		validateFunc func(h host.Host)
	}{
		{
			name: "when the install escalates, its host runs the step and does not refuse it",
			validateFunc: func(h host.Host) {
				_, err := host.Escalate[any](context.Background(), h, "nosuch", "step", nil)
				s.NotErrorIs(err, host.ErrNoEscalator)
				s.ErrorContains(err, "no behavior nosuch")
			},
		},
		{
			name: "it is this host, and keeps the state of its files in the local state",
			validateFunc: func(h host.Host) {
				name, err := os.Hostname()
				s.Require().NoError(err)
				s.Equal(name, h.Hostname())
				s.Same(log, h.Logger)
				s.Equal("file-state", h.FileStateBucket)
				s.NotNil(h.FileState)
				s.NotNil(h.Exec)
				s.NotNil(h.Now)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(privileged.LocalHost(log))
		})
	}
}
