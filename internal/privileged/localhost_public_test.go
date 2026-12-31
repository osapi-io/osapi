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
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/privileged"
)

// LocalHostPublicTestSuite holds that osapi install runs each privileged
// step in its own process. A host with no Escalator refused each one, such
// as group create, before a broker existed (osapi-io/osapi#2043).
type LocalHostPublicTestSuite struct {
	suite.Suite
}

func TestLocalHostPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LocalHostPublicTestSuite))
}

func (s *LocalHostPublicTestSuite) TearDownSubTest() {
	privileged.ResetGetIdentityFn()
}

func (s *LocalHostPublicTestSuite) TestLocalHost() {
	log := slog.New(slog.DiscardHandler)
	// named is the name that LocalHost gives the read of the identity.
	var named string

	tests := []struct {
		name         string
		identityErr  error
		validateFunc func(h host.Host, err error)
	}{
		{
			name: "when the install escalates, its host runs the step and does not refuse it",
			validateFunc: func(h host.Host, err error) {
				s.Require().NoError(err)
				_, err = host.Escalate[any](context.Background(), h, "nosuch", "step", nil)
				s.NotErrorIs(err, host.ErrNoEscalator)
				s.ErrorContains(err, "no behavior nosuch")
			},
		},
		{
			name: "it is this host, and keeps the state of its files in the local state",
			validateFunc: func(h host.Host, err error) {
				s.Require().NoError(err)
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
		{
			name: "it keys the records of its files by the machine ID of this host",
			validateFunc: func(h host.Host, err error) {
				s.Require().NoError(err)
				s.Equal("2d8f6b1e4a9c3e7f0b5d8a2c6e1f4b9d", h.ID())
			},
		},
		{
			name: "it gives the read of the identity the name of the kernel, so the read " +
				"runs no hostname",
			validateFunc: func(_ host.Host, err error) {
				s.Require().NoError(err)
				name, err := os.Hostname()
				s.Require().NoError(err)
				s.Equal(name, named)
			},
		},
		{
			name:        "when the machine ID of this host cannot be read, there is no host",
			identityErr: errors.New("resolve machine-id: the host has none"),
			validateFunc: func(_ host.Host, err error) {
				s.EqualError(err, "resolve machine-id: the host has none")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			privileged.SetGetIdentityFn(func(_ avfs.VFS, name string) (*identity.Identity, error) {
				named = name
				if tc.identityErr != nil {
					return nil, tc.identityErr
				}

				return &identity.Identity{MachineID: "2d8f6b1e4a9c3e7f0b5d8a2c6e1f4b9d"}, nil
			})

			tc.validateFunc(privileged.LocalHost(log, time.Minute))
		})
	}
}
