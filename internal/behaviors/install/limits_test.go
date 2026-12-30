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
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/stretchr/testify/suite"
)

type LimitsTestSuite struct {
	suite.Suite
}

func TestLimitsTestSuite(t *testing.T) {
	suite.Run(t, new(LimitsTestSuite))
}

// runner answers systemctl --version as systemd 255.
type runner struct{}

func (runner) Execute(
	_ context.Context,
	_ string,
	_ ...string,
) ([]byte, error) {
	return []byte("systemd 255 (255.4-1ubuntu8)\n+PAM +AUDIT\n"), nil
}

func (s *LimitsTestSuite) TestHostFacts() {
	tests := []struct {
		name         string
		files        map[string]string
		validateFunc func(f limitFacts, err error)
	}{
		{
			name: "when the host has its memory and cgroup v2, gohai reads the memory and the controllers",
			files: map[string]string{
				"/proc/meminfo": "MemTotal:        8388608 kB\nMemFree:         1048576 kB\n" +
					"MemAvailable:    4194304 kB\n",
				"/sys/fs/cgroup/cgroup.controllers": "cpuset cpu io memory pids\n",
			},
			validateFunc: func(f limitFacts, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(8<<30), f.memory)
				s.Equal("v2", f.version)
				s.Subset(f.controllers, []string{"cpu", "io", "memory", "pids"})
			},
		},
		{
			name:  "when the memory of the host does not read, it is the error",
			files: map[string]string{"/sys/fs/cgroup/cgroup.controllers": "cpu\n"},
			validateFunc: func(_ limitFacts, err error) {
				s.ErrorContains(err, "read the memory of the host")
			},
		},
		{
			name:  "when the cgroups of the host do not read, it is the error",
			files: map[string]string{"/proc/meminfo": "MemTotal:        8388608 kB\n"},
			validateFunc: func(_ limitFacts, err error) {
				s.ErrorContains(err, "read the cgroups of the host")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			for path, body := range tc.files {
				s.Require().NoError(fs.MkdirAll(dirOf(path), 0o755))
				s.Require().NoError(fs.WriteFile(path, []byte(body), 0o644))
			}
			tc.validateFunc(hostFacts(context.Background(),
				source.Sources{FS: fs, Exec: runner{}, Family: "debian"}))
		})
	}
}

// dirOf is the directory of path.
func dirOf(
	path string,
) string {
	for i := len(path) - 1; i > 0; i-- {
		if path[i] == '/' {
			return path[:i]
		}
	}

	return "/"
}
