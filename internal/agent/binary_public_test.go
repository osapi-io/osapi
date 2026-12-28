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

package agent_test

import (
	"errors"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/agent"
)

type BinaryPublicTestSuite struct {
	suite.Suite
}

func (s *BinaryPublicTestSuite) TearDownSubTest() {
	agent.ResetExecutable()
}

func (s *BinaryPublicTestSuite) TestBinarySum() {
	tests := []struct {
		name         string
		executable   func() (string, error)
		setup        func(fs avfs.VFS)
		validateFunc func(sum string)
	}{
		{
			name:       "when the binary reads, it is its SHA-256 in hex",
			executable: func() (string, error) { return "/usr/local/bin/osapi", nil },
			setup: func(fs avfs.VFS) {
				s.Require().NoError(fs.MkdirAll("/usr/local/bin", 0o755))
				s.Require().
					NoError(fs.WriteFile("/usr/local/bin/osapi", []byte("osapi 1.1.0"), 0o755))
			},
			validateFunc: func(sum string) {
				s.Equal("282721ce79a6517f6c85b31c7b3bbdbaab1122e21c2fb82f562333838d6756c9", sum)
			},
		},
		{
			name:       "when the path of the binary is not known, it is empty",
			executable: func() (string, error) { return "", errors.New("no path") },
			setup:      func(avfs.VFS) {},
			validateFunc: func(sum string) {
				s.Empty(sum)
			},
		},
		{
			name:       "when the binary is not there, it is empty",
			executable: func() (string, error) { return "/usr/local/bin/osapi", nil },
			setup:      func(avfs.VFS) {},
			validateFunc: func(sum string) {
				s.Empty(sum)
			},
		},
		{
			name:       "when the binary does not read, it is empty",
			executable: func() (string, error) { return "/usr/local/bin/osapi", nil },
			setup: func(fs avfs.VFS) {
				s.Require().NoError(fs.MkdirAll("/usr/local/bin/osapi", 0o755))
			},
			validateFunc: func(sum string) {
				s.Empty(sum)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			tc.setup(fs)
			agent.SetExecutable(tc.executable)

			tc.validateFunc(agent.ExportBinarySum(fs))
		})
	}
}

func TestBinaryPublicTestSuite(t *testing.T) { suite.Run(t, new(BinaryPublicTestSuite)) }
