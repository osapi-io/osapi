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
	"errors"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/config"
)

// InstallDepsTestSuite checks what installDeps wires: osapi install reads
// the file system of the process.
type InstallDepsTestSuite struct {
	suite.Suite
}

func TestInstallDepsTestSuite(t *testing.T) {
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

// TestUIURL: the URL of the UI that osapi install prints.
func (s *InstallDepsTestSuite) TestUIURL() {
	named := func() (string, error) { return "hub", nil }
	tests := []struct {
		name     string
		config   func(*config.Config)
		hostname func() (string, error)
		want     string
	}{
		{
			name:     "when the config has the URL of the UI, it is that URL",
			config:   func(c *config.Config) { c.Controller.UI.URL = "https://ops.example.com" },
			hostname: named,
			want:     "https://ops.example.com",
		},
		{
			name:     "when the API has TLS, it is https on the host and the port of the API",
			config:   func(c *config.Config) { c.Controller.API.TLS.Enabled = true },
			hostname: named,
			want:     "https://hub:8080",
		},
		{
			name:     "when the API has no TLS, it is http",
			config:   func(*config.Config) {},
			hostname: named,
			want:     "http://hub:8080",
		},
		{
			name:     "when the name of the host does not read, there is no URL",
			config:   func(*config.Config) {},
			hostname: func() (string, error) { return "", errors.New("no name") },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var c config.Config
			c.Controller.API.Port = 8080
			tc.config(&c)
			s.Equal(tc.want, uiURL(c, tc.hostname))
		})
	}
}
