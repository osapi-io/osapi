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

package install_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/cli/commands/agentcmd"
	"github.com/osapi-io/osapi/internal/cli/commands/controllercmd"
	"github.com/osapi-io/osapi/internal/cli/commands/natsserver"
	// The owner of the crypto section, whose suite each config has.
	_ "github.com/osapi-io/osapi/internal/cli/commands/pkikey"
	"github.com/osapi-io/osapi/internal/cli/commands/signercmd"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/validation"
)

type LayoutPublicTestSuite struct {
	suite.Suite
}

func (s *LayoutPublicTestSuite) TestControllerConfig() {
	tests := []struct {
		name         string
		creds        bool
		url          string
		in           install.UpdateInput
		validateFunc func(got string)
	}{
		{
			name: "when a tracing endpoint and its TLS are given, the controller sends its traces there",
			url:  "https://ops.example.com",
			in: install.UpdateInput{
				Tracing: "hub.example.com:4317", TracingTLS: true,
				TracingServerName: "hub.example.com", TracingCAFile: "/etc/ssl/collector.pem",
			},
			validateFunc: func(got string) {
				s.Contains(got, "telemetry:\n    tracing:\n        enabled: true\n"+
					"        exporter: otlp\n        otlp_endpoint: hub.example.com:4317\n"+
					"        tls:\n            ca_file: /etc/ssl/collector.pem\n"+
					"            enabled: true\n            server_name: hub.example.com\n")
			},
		},
		{
			name: "when no tracing endpoint is given, the controller has no telemetry",
			url:  "https://ops.example.com",
			validateFunc: func(got string) {
				s.NotContains(got, "telemetry:")
			},
		},
		{
			name:  "when a URL and the credentials of NATS are given, the join has both",
			creds: true,
			url:   "https://ops.example.com",
			validateFunc: func(got string) {
				s.Contains(got, "urls:\n            - tls://ops.example.com:4222\n")
				s.Contains(got, "signing_key_file: ")
			},
		},
		{
			name: "when a URL is given, it is the URL of the API and of the UI",
			url:  "https://ops.example.com",
			validateFunc: func(got string) {
				s.Contains(got, "url: https://ops.example.com\n")
				s.Contains(got, "tls:\n            enabled: true\n")
				s.Contains(got, "ui:\n        url: https://ops.example.com\n")
				s.Contains(got, "join:\n        urls:\n            - tls://ops.example.com:4222\n")
			},
		},
		{
			name: "when the URL is of http, it turns TLS off",
			url:  "http://ops.example.com",
			validateFunc: func(got string) {
				s.Contains(got, "url: http://ops.example.com\n")
				s.Contains(got, "tls:\n            enabled: false\n")
				s.Contains(got, "ui:\n        url: http://ops.example.com\n")
				s.NotContains(got, "enabled: true")
			},
		},
		{
			name: "when no URL is given, the config has neither",
			validateFunc: func(got string) {
				s.NotContains(got, "url:")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(install.ControllerConfigBody(tc.creds, tc.url, tc.in))
		})
	}
}

func (s *LayoutPublicTestSuite) TestNATSConfig() {
	tests := []struct {
		name         string
		url          string
		in           install.UpdateInput
		validateFunc func(got string)
	}{
		{
			name: "when a tracing endpoint is given, NATS sends its traces there",
			url:  "https://ops.example.com",
			in:   install.UpdateInput{Tracing: "hub.example.com:4317"},
			validateFunc: func(got string) {
				s.Contains(got, "telemetry:\n    tracing:\n        enabled: true\n"+
					"        exporter: otlp\n        otlp_endpoint: hub.example.com:4317\n")
				s.NotContains(got, "        tls:")
			},
		},
		{
			name: "when no tracing endpoint is given, NATS has no telemetry",
			url:  "https://ops.example.com",
			validateFunc: func(got string) {
				s.NotContains(got, "telemetry:")
			},
		},
		{
			name: "when a URL is given, NATS has its host on the port of NATS",
			url:  "https://ops.example.com",
			validateFunc: func(got string) {
				s.Contains(got, "url: tls://ops.example.com:4222\n")
			},
		},
		{
			name: "when a URL is given, NATS listens on each interface, so another host joins it",
			url:  "https://ops.example.com",
			validateFunc: func(got string) {
				s.Contains(got, "host: 0.0.0.0\n")
			},
		},
		{
			name: "when no URL is given, NATS has none",
			validateFunc: func(got string) {
				s.NotContains(got, "url:")
			},
		},
		{
			name: "when no URL is given, NATS listens on loopback only, its default",
			validateFunc: func(got string) {
				s.NotContains(got, "host:")
			},
		},
		{
			name: "when the URL does not parse, NATS has none",
			url:  ":bad",
			validateFunc: func(got string) {
				s.NotContains(got, "url:")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(install.NATSConfigBody(tc.url, tc.in))
		})
	}
}

// TestConfigsPass reads each config that the install writes with no unknown
// key, and runs the checks of osapi config validate on it, so a key that is
// renamed or removed fails here.
func (s *LayoutPublicTestSuite) TestConfigsPass() {
	tests := []struct {
		name string
		body string
	}{
		{
			name: "the config of NATS, with a URL",
			body: install.NATSConfigBody("https://ops.example.com", install.UpdateInput{}),
		},
		{
			name: "the config of NATS, with a tracing endpoint",
			body: install.NATSConfigBody("https://ops.example.com", install.UpdateInput{
				Tracing: "collector.example.com:4317",
			}),
		},
		{
			name: "the config of the controller, with a URL and the credentials of NATS",
			body: install.ControllerConfigBody(
				true,
				"https://ops.example.com",
				install.UpdateInput{},
			),
		},
		{
			name: "the config of the controller, with a tracing endpoint and its TLS",
			body: install.ControllerConfigBody(true, "https://ops.example.com", install.UpdateInput{
				Tracing: "collector.example.com:4317", TracingTLS: true,
				TracingServerName: "collector.example.com", TracingCAFile: "/etc/ssl/collector.pem",
			}),
		},
		{
			name: "the config of the controller, with neither",
			body: install.ControllerConfigBody(false, "", install.UpdateInput{}),
		},
		{
			name: "the config of an agent, with labels",
			body: install.AgentConfigBody(
				"tls://ops.example.com:4222?token=t",
				map[string]string{"role": "web"},
				install.UpdateInput{},
			),
		},
		{
			name: "the config of an agent, with a tracing endpoint and its TLS",
			body: install.AgentConfigBody(
				"tls://ops.example.com:4222?token=t", nil, install.UpdateInput{
					Tracing:           "collector.example.com:4317",
					TracingTLS:        true,
					TracingServerName: "collector.example.com",
					TracingCAFile:     "/etc/ssl/collector.pem",
				},
			),
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			path := filepath.Join(s.T().TempDir(), "osapi.yaml")
			s.Require().NoError(os.WriteFile(path, []byte(tc.body), 0o600))
			file := viper.New()
			file.SetConfigFile(path)
			s.Require().NoError(file.ReadInConfig())
			s.Require().NoError(file.UnmarshalExact(&config.Config{}))

			var c config.Config
			_, err := config.Read(viper.New(), path, &c)
			s.Require().NoError(err)
			s.Empty(config.Validate(context.Background(), &c))
		})
	}
}

// TestDefaults checks that the install makes the directories that each
// component reads by default: a command of the admin, as root, finds each
// with no config.
func (s *LayoutPublicTestSuite) TestDefaults() {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"the store of NATS", install.NATSStoreDir, natsserver.Defaults.Server.StoreDir},
		{"the keys of NATS", install.NATSKeyDir, natsserver.Defaults.Server.KeyDir},
		{"the keys of the controller", install.ControllerKeyDir, controllercmd.Defaults.PKI.KeyDir},
		{"the keys of the signer", install.SignerDir, signercmd.Defaults.KeyDir},
		{"the keys of the agent", install.AgentKeyDir, agentcmd.Defaults.PKI.KeyDir},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.got)
		})
	}
}

// TestOsapiPaths: a request cannot name a path that the install makes, as the
// rule not_osapi_path knows each one.
func (s *LayoutPublicTestSuite) TestOsapiPaths() {
	tests := []struct {
		name string
		path string
	}{
		{name: "when it is the binary", path: install.Binary},
		{name: "when it is the SHA-256 of the binary", path: install.BinarySum},
		{name: "when it is the state", path: install.StateDir},
		{name: "when it is the config of NATS", path: install.NATSConfig},
		{name: "when it is the config of the controller", path: install.ControllerConfig},
		{name: "when it is the config of the agent", path: install.AgentConfig},
		{name: "when it is the unit of the agent", path: install.AgentUnit},
		{name: "when it is the AppArmor profile of the agent", path: install.ProfileFile},
		{name: "when it is the SELinux module", path: install.PolicyFile},
		{name: "when it is the socket of the broker", path: privileged.Socket},
		{name: "when it is the enabled list of the broker", path: privileged.EnabledPath},
		{name: "when it is the directory of the rescue", path: rescue.RescueDir},
		{name: "when it is the directory of the checks", path: rescue.CheckDir},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.True(validation.OsapiPath(tc.path))
		})
	}
}

func TestLayoutPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LayoutPublicTestSuite))
}
