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

package signercmd_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/signercmd"
	"github.com/osapi-io/osapi/internal/config"
)

type MethodsPublicTestSuite struct {
	suite.Suite

	log    *bytes.Buffer
	states []string
}

func TestMethodsPublicTestSuite(t *testing.T) { suite.Run(t, new(MethodsPublicTestSuite)) }

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.log = &bytes.Buffer{}
	s.states = nil
}

// deps are the deps of a signer whose socket is in a new short directory,
// and whose controller is the user of the test.
func (s *MethodsPublicTestSuite) deps() signercmd.Deps {
	dir, err := os.MkdirTemp("", "sg")
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.Require().NoError(os.RemoveAll(dir)) })
	var c config.Config
	c.Signer = signercmd.Defaults
	c.Signer.Socket = filepath.Join(dir, "signer.sock")
	c.Signer.KeyDir = s.T().TempDir()

	return signercmd.Deps{
		Config: c,
		Logger: slog.New(slog.NewTextHandler(s.log, nil)),
		FS:     osfs.NewWithNoIdm(),
		LookupUID: func(name string) (uint32, error) {
			s.Equal("osapi-controller", name)

			return uint32(os.Getuid()), nil
		},
		Notify: func(state string) error {
			s.states = append(s.states, state)

			return nil
		},
	}
}

func (s *MethodsPublicTestSuite) TestStart() {
	tests := []struct {
		name         string
		change       func(d *signercmd.Deps)
		validateFunc func(r command.Running, d signercmd.Deps, err error)
	}{
		{
			name: "when it starts, the signer listens, and tells systemd that it is ready",
			validateFunc: func(r command.Running, d signercmd.Deps, err error) {
				s.Require().NoError(err)
				s.Require().Len(r.Components, 1)
				s.Require().NoError(r.Components[0].Start())
				r.Components[0].Stop(context.Background())
				s.Equal([]string{"READY=1"}, s.states)
				s.Contains(s.log.String(), "signer listening")
				s.Contains(s.log.String(), "socket="+d.Config.Signer.Socket)
			},
		},
		{
			name: "when systemd does not hear it, it warns, and starts",
			change: func(d *signercmd.Deps) {
				d.Notify = func(string) error { return errors.New("no socket") }
			},
			validateFunc: func(r command.Running, _ signercmd.Deps, err error) {
				s.Require().NoError(err)
				s.Len(r.Components, 1)
				s.Contains(s.log.String(), "systemd does not know that the signer is ready")
			},
		},
		{
			name: "when the timeout is not a duration, it does not start",
			change: func(d *signercmd.Deps) {
				d.Config.Signer.Timeout = "soon"
			},
			validateFunc: func(_ command.Running, _ signercmd.Deps, err error) {
				s.ErrorContains(err, "parse signer.timeout")
			},
		},
		{
			name: "when the user of the controller is not on the host, it does not start",
			change: func(d *signercmd.Deps) {
				d.LookupUID = func(string) (uint32, error) { return 0, errors.New("unknown user") }
			},
			validateFunc: func(_ command.Running, _ signercmd.Deps, err error) {
				s.EqualError(err, "the user of the controller, osapi-controller: unknown user")
			},
		},
		{
			name: "when the socket cannot be made, it does not start",
			change: func(d *signercmd.Deps) {
				d.Config.Signer.Socket = filepath.Join(s.T().TempDir(), "none", "signer.sock")
			},
			validateFunc: func(_ command.Running, _ signercmd.Deps, err error) {
				s.ErrorContains(err, "listen on ")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps()
			if tc.change != nil {
				tc.change(&d)
			}

			r, err := signercmd.Start(context.Background(), d)

			tc.validateFunc(r, d, err)
		})
	}
}
