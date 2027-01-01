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
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behaviors/install"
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

// TestInstallAudit: osapi install writes its audit entries to the
// controller of its host. A host with no config of the controller, such as
// the host of an agent, keeps no audit log, so the entry is a line of the
// log and the install keeps nothing in install.audit (osapi-io/osapi#2486).
func (s *InstallDepsTestSuite) TestInstallAudit() {
	// installAudit reads the path of the host, not appFs.
	if _, err := os.Stat(install.ControllerConfig); err == nil {
		s.T().Skip("this host has the config of a controller")
	}
	tests := []struct {
		name         string
		env          map[string]string
		validateFunc func(err error, log string)
	}{
		{
			name: "when the host has no config of the controller, the entry is a line of " +
				"the log and not an error",
			validateFunc: func(err error, log string) {
				s.NoError(err)
				s.Contains(log, "an agent host keeps no local audit log")
				s.Contains(log, "action=install.migrate")
			},
		},
		{
			name: "when the config of the controller does not parse, it is the error",
			env:  map[string]string{"OSAPI_CONTROLLER_API_PORT": "not-a-port"},
			validateFunc: func(err error, log string) {
				s.ErrorContains(err, "read /etc/osapi/controller.yaml")
				s.NotContains(log, "an agent host keeps no local audit log")
			},
		},
	}
	was := logger
	defer func() { logger = was }()
	for _, tc := range tests {
		s.Run(tc.name, func() {
			for k, v := range tc.env {
				s.T().Setenv(k, v)
			}
			var buf bytes.Buffer
			logger = slog.New(slog.NewTextHandler(&buf, nil))

			err := installAudit(context.Background(), audit.Entry{Action: "install.migrate"})

			tc.validateFunc(err, buf.String())
		})
	}
}
