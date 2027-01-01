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

package managedfile_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
)

type SettingsPublicTestSuite struct {
	suite.Suite
}

func (s *SettingsPublicTestSuite) TearDownSubTest() {
	internalbehavior.Lookup(managedfile.Name).SetSettings(nil)
}

func (s *SettingsPublicTestSuite) TestStaging() {
	tests := []struct {
		name         string
		staging      string
		validateFunc func(err error)
	}{
		{
			name:    "when the staging is the default, it is valid",
			staging: managedfile.Defaults.Staging,
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:    "when the staging is another directory in the state of the agent, it is valid",
			staging: "/var/lib/osapi/agent/large",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:    "when the staging is out of the state of the agent, it is refused",
			staging: "/srv/staging",
			validateFunc: func(err error) {
				s.ErrorContains(err, "Settings.Staging")
			},
		},
		{
			name:    "when the staging is the state of the agent itself, it is refused",
			staging: "/var/lib/osapi/agent",
			validateFunc: func(err error) {
				s.ErrorContains(err, "Settings.Staging")
			},
		},
		{
			name:    "when the staging is not clean, it is refused",
			staging: "/var/lib/osapi/agent/../agent/pki",
			validateFunc: func(err error) {
				s.ErrorContains(err, "Settings.Staging")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			cfg := managedfile.Defaults
			cfg.Staging = tc.staging

			tc.validateFunc(validation.Instance().Struct(cfg))
		})
	}
}

func (s *SettingsPublicTestSuite) TestSetStaging() {
	tests := []struct {
		name         string
		dir          string
		validateFunc func(err error)
	}{
		{
			name: "when the broker names a directory in the state of the agent, the settings have it",
			dir:  "/var/lib/osapi/agent/large",
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal("/var/lib/osapi/agent/large", managedfile.Staging())
			},
		},
		{
			name: "when the broker names a directory out of the state of the agent, it is refused",
			dir:  "/srv/staging",
			validateFunc: func(err error) {
				s.ErrorContains(err, `behaviors.managedfile.staging "/srv/staging"`)
				s.Equal(managedfile.Defaults.Staging, managedfile.Staging())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(managedfile.SetStaging(context.Background(), tc.dir))
		})
	}
}

func TestSettingsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SettingsPublicTestSuite))
}
