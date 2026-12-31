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

package integration_test

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

// maxSocketPath is the longest path of a Unix socket that each host of the
// suite takes: sun_path holds 104 bytes on macOS, with its last byte 0.
const maxSocketPath = 103

// signerSocket is the socket of the signer of the server in dir, which a
// process of the suite runs. A dir under the TMPDIR of macOS can make the
// path too long for a socket, and the signer then fails to listen with
// "bind: invalid argument". Thus a path that is too long becomes a short
// path in /tmp, named for dir, so each call for dir gives the same path.
func signerSocket(
	dir string,
) string {
	path := filepath.Join(dir, "signer.sock")
	if len(path) <= maxSocketPath {
		return path
	}
	sum := sha256.Sum256([]byte(dir))

	return filepath.Join("/tmp", "osapi-signer-"+hex.EncodeToString(sum[:8])+".sock")
}

type SocketTestSuite struct {
	suite.Suite
}

func (s *SocketTestSuite) TestSignerSocket() {
	long := "/tmp/" + strings.Repeat("d", 100) + "/fixture-1"

	tests := []struct {
		name         string
		dir          string
		validateFunc func(path string)
	}{
		{
			name: "when the dir is short, the socket is in the dir",
			dir:  "/tmp/osapi-integration-1/fixture-2",
			validateFunc: func(path string) {
				s.Equal("/tmp/osapi-integration-1/fixture-2/signer.sock", path)
			},
		},
		{
			name: "when the dir is too long, the socket is a short path in /tmp for that dir",
			dir:  long,
			validateFunc: func(path string) {
				s.LessOrEqual(len(path), maxSocketPath)
				s.True(strings.HasPrefix(path, "/tmp/osapi-signer-"))
				s.Equal(path, signerSocket(long))
				s.NotEqual(path, signerSocket(long+"1"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(signerSocket(tc.dir))
		})
	}
}

func TestSocketTestSuite(t *testing.T) {
	suite.Run(t, new(SocketTestSuite))
}
