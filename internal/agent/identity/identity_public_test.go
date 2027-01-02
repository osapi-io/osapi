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

package identity_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/agent/identity"
)

// IdentityPublicTestSuite tests the identity of the agent, and the read of
// the machine ID through gohai.
type IdentityPublicTestSuite struct {
	suite.Suite
}

func (suite *IdentityPublicTestSuite) TearDownSubTest() {
	identity.ResetGetMachineIDFn()
	identity.ResetGetAgentHostnameFn()
	identity.ResetOSPlatform()
}

func (suite *IdentityPublicTestSuite) TestGetIdentity() {
	tests := []struct {
		name           string
		configHostname string
		machineIDFn    func(avfs.VFS) (string, error)
		hostnameFn     func(string) (string, error)
		validateFunc   func(*identity.Identity, error)
	}{
		{
			name:           "when config hostname is provided and machine-id succeeds",
			configHostname: "my-host",
			machineIDFn: func(_ avfs.VFS) (string, error) {
				return "abc123", nil
			},
			validateFunc: func(got *identity.Identity, err error) {
				require.NoError(suite.T(), err)
				require.NotNil(suite.T(), got)
				assert.Equal(suite.T(), "abc123", got.MachineID)
				assert.Equal(suite.T(), "my-host", got.Hostname)
			},
		},
		{
			name:           "when the machine ID has upper case and hyphens, the identity has its key form",
			configHostname: "my-host",
			machineIDFn: func(_ avfs.VFS) (string, error) {
				return "4C4C4544-0042-3510", nil
			},
			validateFunc: func(got *identity.Identity, err error) {
				require.NoError(suite.T(), err)
				assert.Equal(suite.T(), "4c4c4544_0042_3510", got.MachineID)
			},
		},
		{
			name:           "when config hostname is empty falls back to system hostname",
			configHostname: "",
			machineIDFn: func(_ avfs.VFS) (string, error) {
				return "abc123", nil
			},
			validateFunc: func(got *identity.Identity, err error) {
				require.NoError(suite.T(), err)
				require.NotNil(suite.T(), got)
				assert.Equal(suite.T(), "abc123", got.MachineID)
				assert.NotEmpty(suite.T(), got.Hostname)
			},
		},
		{
			name:           "when the host gives no name, the identity has the error",
			configHostname: "",
			machineIDFn: func(_ avfs.VFS) (string, error) {
				return "abc123", nil
			},
			hostnameFn: func(string) (string, error) {
				return "unknown", errors.New("read the hostname: it is empty")
			},
			validateFunc: func(got *identity.Identity, err error) {
				require.NoError(suite.T(), err)
				require.NotNil(suite.T(), got)
				assert.Equal(suite.T(), "unknown", got.Hostname)
				assert.EqualError(suite.T(), got.HostnameErr, "read the hostname: it is empty")
			},
		},
		{
			name:           "when machine-id resolution fails",
			configHostname: "my-host",
			machineIDFn: func(_ avfs.VFS) (string, error) {
				return "", fmt.Errorf("read machine-id: file not found")
			},
			validateFunc: func(got *identity.Identity, err error) {
				require.Error(suite.T(), err)
				assert.Contains(suite.T(), err.Error(), "machine-id")
				assert.Nil(suite.T(), got)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			fs := memfs.New()

			if tc.machineIDFn != nil {
				identity.SetGetMachineIDFn(tc.machineIDFn)
			}
			if tc.hostnameFn != nil {
				identity.SetGetAgentHostnameFn(tc.hostnameFn)
			}

			tc.validateFunc(identity.GetIdentity(fs, tc.configHostname))
		})
	}
}

func (suite *IdentityPublicTestSuite) TestDefaultGetMachineID() {
	tests := []struct {
		name     string
		platform string
		files    map[string]string
		// dirs are directories that the test makes, such as one in place
		// of a file.
		dirs    []string
		wantID  string
		wantErr string
	}{
		{
			name:     "when platform is linux reads /etc/machine-id",
			platform: "linux",
			files:    map[string]string{"/etc/machine-id": "0123456789abcdef0123456789abcdef\n"},
			wantID:   "0123456789abcdef0123456789abcdef",
		},
		{
			name:     "when /etc/machine-id has white space around the ID",
			platform: "linux",
			files: map[string]string{
				"/etc/machine-id": "  0123456789abcdef0123456789abcdef  \n",
			},
			wantID: "0123456789abcdef0123456789abcdef",
		},
		{
			name:     "when /etc/machine-id is missing reads the dbus machine ID",
			platform: "linux",
			files: map[string]string{
				"/var/lib/dbus/machine-id": "fedcba9876543210fedcba9876543210\n",
			},
			wantID: "fedcba9876543210fedcba9876543210",
		},
		{
			name:     "when the host has no machine ID",
			platform: "linux",
			files:    map[string]string{"/etc/machine-id": "   \n"},
			wantErr:  "read the machine ID: the host has none",
		},
		{
			name:     "when /etc/machine-id cannot be read",
			platform: "linux",
			dirs:     []string{"/etc/machine-id"},
			wantErr:  "read the machine ID: read /etc/machine-id",
		},
		{
			name:     "when the platform is macOS returns error",
			platform: "darwin",
			wantErr:  "unsupported platform: darwin",
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			identity.SetOSPlatform(tc.platform)
			fs := memfs.New()
			for _, dir := range tc.dirs {
				require.NoError(suite.T(), fs.MkdirAll(dir, 0o755))
			}
			for path, data := range tc.files {
				require.NoError(suite.T(), fs.MkdirAll("/etc", 0o755))
				require.NoError(suite.T(), fs.MkdirAll("/var/lib/dbus", 0o755))
				require.NoError(suite.T(), avfs.WriteFile(fs, path, []byte(data), 0o644))
			}

			got, err := identity.ExportDefaultGetMachineID(fs)
			if tc.wantErr != "" {
				assert.ErrorContains(suite.T(), err, tc.wantErr)

				return
			}
			require.NoError(suite.T(), err)
			assert.Equal(suite.T(), tc.wantID, got)
		})
	}
}

func TestIdentityPublicTestSuite(t *testing.T) {
	suite.Run(t, new(IdentityPublicTestSuite))
}
