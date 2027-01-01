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
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/install"
)

type MigratePublicTestSuite struct {
	suite.Suite
}

func TestMigratePublicTestSuite(t *testing.T) {
	suite.Run(t, new(MigratePublicTestSuite))
}

func (s *MigratePublicTestSuite) TestStops() {
	tests := []struct {
		name         string
		in           []install.Migration
		validateFunc func(got []string)
	}{
		{
			name: "when a pending migration stops a unit that carries the install, it names it",
			in: []install.Migration{
				{Name: "move-agent", State: "pending", Stops: []string{"osapi-agent.service"}},
				{Name: "move-nats", State: "failed", Stops: []string{"osapi-nats"}},
				{Name: "move-broker", State: "pending", Stops: []string{"osapi-privileged.socket"}},
			},
			validateFunc: func(got []string) {
				s.Equal([]string{"move-agent", "move-nats", "move-broker"}, got)
			},
		},
		{
			name: "when the migration ran or stops another unit, it names none",
			in: []install.Migration{
				{Name: "move-agent", State: "ran", Stops: []string{"osapi-agent"}},
				{Name: "move-key", State: "pending", Stops: []string{"osapi-controller"}},
			},
			validateFunc: func(got []string) {
				s.Empty(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(install.Stops(tt.in))
		})
	}
}

func (s *MigratePublicTestSuite) TestBuildVersion() {
	tests := []struct {
		name         string
		info         *debug.BuildInfo
		validateFunc func(got string)
	}{
		{
			name: "when the build has build information, the version is its main module's",
			info: &debug.BuildInfo{Main: debug.Module{Version: "v0.7.0"}},
			validateFunc: func(got string) {
				s.Equal("v0.7.0", got)
			},
		},
		{
			name: "when the build has no build information, the version is empty",
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			install.SetReadBuildInfo(func() (*debug.BuildInfo, bool) {
				return tt.info, tt.info != nil
			})
			tt.validateFunc(install.BuildVersion())
		})
	}
}

func (s *MigratePublicTestSuite) TearDownSubTest() {
	install.ResetReadBuildInfo()
}

func (s *MigratePublicTestSuite) TestFailedMigration() {
	tests := []struct {
		name         string
		msg          string
		validateFunc func(got install.Migration, ok bool)
	}{
		{
			name: "when the error of an install names a migration, it is that migration, failed",
			msg:  "install install: the migration 0005 acme.move-store: the two files differ",
			validateFunc: func(got install.Migration, ok bool) {
				s.True(ok)
				s.Equal(install.Migration{
					Number: 5, Name: "acme.move-store", State: "failed",
					Why: "the two files differ",
				}, got)
			},
		},
		{
			name: "when the error has more lines, the why keeps them",
			msg:  "the migration 0001 move-key: boom\nwrite the ledger: disk full",
			validateFunc: func(got install.Migration, ok bool) {
				s.True(ok)
				s.Equal("boom\nwrite the ledger: disk full", got.Why)
			},
		},
		{
			name: "when the error names no migration, there is none",
			msg:  "install install: boom",
			validateFunc: func(got install.Migration, ok bool) {
				s.False(ok)
				s.Zero(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, ok := install.FailedMigration(tc.msg)
			tc.validateFunc(got, ok)
		})
	}
}
