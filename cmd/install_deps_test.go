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

package cmd

import (
	"context"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/host"
)

// InstallDepsTestSuite holds that osapi install runs each privileged step
// in its own process. A host with no Escalator refused each one, such as
// group create, before a broker existed (osapi-io/osapi#2043).
type InstallDepsTestSuite struct {
	suite.Suite
}

func TestInstallDepsTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(InstallDepsTestSuite))
}

// TestInstallDeps: osapi install looks for a file through the file system
// of the process, so a test gives it one in memory (osapi-io/osapi#1739).
func (s *InstallDepsTestSuite) TestInstallDeps() {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{
			name: "when the file system has the file it exists",
			path: "/etc/osapi/osapi.yaml",
			want: true,
		},
		{
			name: "when the file system does not have the file it does not exist",
			path: "/etc/osapi/nosuch.yaml",
			want: false,
		},
	}
	was := appFs
	defer func() { appFs = was }()
	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/etc/osapi", 0o755))
			s.Require().NoError(fs.WriteFile("/etc/osapi/osapi.yaml", []byte("{}"), 0o600))
			appFs = fs

			s.Equal(tc.want, installDeps().Exists(tc.path))
		})
	}
}

func (s *InstallDepsTestSuite) TestInstallHost() {
	tests := []struct {
		name         string
		behavior     string
		validateFunc func(err error)
	}{
		{
			name:     "when the install escalates, its host runs the step and does not refuse it",
			behavior: "nosuch",
			validateFunc: func(err error) {
				s.NotErrorIs(err, host.ErrNoEscalator)
				s.ErrorContains(err, "no behavior nosuch")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := host.Escalate[any](context.Background(), installHost(), tc.behavior,
				"step", nil)
			tc.validateFunc(err)
		})
	}
}
