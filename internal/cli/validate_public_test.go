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

package cli_test

import (
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/osapi-io/gohai/pkg/gohai/family"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli"
)

type ValidatePublicTestSuite struct {
	suite.Suite
}

func TestValidatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ValidatePublicTestSuite))
}

func (suite *ValidatePublicTestSuite) TestValidateDistribution() {
	const families = " is not one of [debian suse fedora rhel]"

	tests := []struct {
		name      string
		osRelease string
		wantErr   string
	}{
		{name: "when ubuntu returns no error", osRelease: "ID=ubuntu\nID_LIKE=debian\n"},
		{name: "when debian returns no error", osRelease: "ID=debian\n"},
		{name: "when fedora returns no error", osRelease: "ID=fedora\n"},
		{
			name:      "when openSUSE returns no error",
			osRelease: "ID=\"opensuse-leap\"\nID_LIKE=\"suse opensuse\"\n",
		},
		{name: "when rhel returns no error", osRelease: "ID=\"rhel\"\nID_LIKE=\"fedora\"\n"},
		{
			name:      "when a rebuild of rhel returns no error",
			osRelease: "ID=\"centos\"\nID_LIKE=\"rhel fedora\"\n",
		},
		{
			name:      "when the family has no provider returns the error",
			osRelease: "ID=alpine\n",
			wantErr:   `os family not supported: "alpine"` + families,
		},
		{
			name:      "when the platform has no family returns the error",
			osRelease: "ID=nixos\n",
			wantErr:   `os family not supported: "nixos"` + families,
		},
		{
			name:      "when the host names no platform returns the error",
			osRelease: "NAME=other\n",
			wantErr:   `os family not supported: ""` + families,
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			fs := memfs.New()
			suite.Require().NoError(fs.MkdirAll("/etc", 0o755))
			suite.Require().NoError(fs.WriteFile("/etc/os-release", []byte(tc.osRelease), 0o644))

			err := cli.ValidateDistribution(family.FromFS(fs))

			if tc.wantErr != "" {
				suite.EqualError(err, tc.wantErr)
				return
			}
			suite.NoError(err)
		})
	}
}
