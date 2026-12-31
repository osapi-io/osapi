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

package controller_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller"
)

type DurationsPublicTestSuite struct {
	suite.Suite
}

func TestDurationsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(DurationsPublicTestSuite))
}

func (s *DurationsPublicTestSuite) TestParseDurations() {
	tests := []struct {
		name       string
		cfg        func(*config.Config)
		wantTTL    time.Duration
		wantResync time.Duration
		wantErr    string
	}{
		{
			name:       "when each duration parses gives each, and an empty one is zero",
			cfg:        func(c *config.Config) { c.Controller.Reconcilers.Resync = "10m" },
			wantResync: 10 * time.Minute,
		},
		{
			name:    "when the agent TTL parses gives it",
			cfg:     func(c *config.Config) { c.Controller.Join.AgentTTL = "24h" },
			wantTTL: 24 * time.Hour,
		},
		{
			name:    "when the job timeout does not parse is the error with its key",
			cfg:     func(c *config.Config) { c.Controller.API.JobTimeout = "soon" },
			wantErr: `controller.api.job_timeout: time: invalid duration "soon"`,
		},
		{
			name:    "when the signer timeout does not parse is the error with its key",
			cfg:     func(c *config.Config) { c.Signer.Timeout = "soon" },
			wantErr: `signer.timeout: time: invalid duration "soon"`,
		},
		{
			name:    "when the retired key lifetime does not parse is the error with its key",
			cfg:     func(c *config.Config) { c.Controller.PKI.RetiredKeyLifetime = "soon" },
			wantErr: `controller.pki.retired_key_lifetime: time: invalid duration "soon"`,
		},
		{
			name:    "when the secrets timeout does not parse is the error with its key",
			cfg:     func(c *config.Config) { c.Controller.Secrets.Timeout = "soon" },
			wantErr: `controller.secrets.timeout: time: invalid duration "soon"`,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var cfg config.Config
			tc.cfg(&cfg)

			ttl, resync, err := controller.ExportParseDurations(cfg)

			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantTTL, ttl)
			s.Equal(tc.wantResync, resync)
		})
	}
}
