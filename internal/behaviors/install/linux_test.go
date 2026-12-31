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

package install

import (
	"context"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
)

type LinuxTestSuite struct {
	suite.Suite
}

func TestLinuxTestSuite(t *testing.T) { suite.Run(t, new(LinuxTestSuite)) }

// notAMap is the body of a config that is not a YAML map.
var notAMap = []byte("- a list\n")

func (s *LinuxTestSuite) TestRemoteNATS() {
	tests := []struct {
		name string
		f    fileItem
	}{
		{
			name: "when the config is not a YAML map, it stays as it is",
			f:    fileItem{path: ControllerConfig, body: notAMap},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.f, remoteNATS(tc.f, "nats://nats.example:4222", true))
		})
	}
}

func (s *LinuxTestSuite) TestManaged() {
	tests := []struct {
		name    string
		f       fileItem
		wantErr error
	}{
		{
			name:    "when the new config is not a YAML map, it is ErrConfig",
			f:       fileItem{path: NATSConfig, body: notAMap},
			wantErr: ErrConfig,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			l := &linux{fs: memfs.New()}
			in := UpdateInput{Managed: true, Components: []Part{NATS}}

			got, err := l.managed(context.Background(), in, NATS, tc.f, nil)

			s.ErrorIs(err, tc.wantErr)
			s.Equal(tc.f, got)
		})
	}
}
