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

package config_test

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/config"
)

type UnknownPublicTestSuite struct {
	suite.Suite
}

// TestWarnUnknown checks the keys that Unknown finds in a file, and that
// WarnUnknown logs one warning for each, with its name and the fix.
func (s *UnknownPublicTestSuite) TestWarnUnknown() {
	tests := []struct {
		name string
		// file is the content of the file, and none a path with no file.
		file string
		none bool
		want []string
	}{
		{
			name: "when osapi has each key, there is no warning",
			file: "agent:\n  max_jobs: 2\n",
		},
		{
			name: "when osapi does not have a key, its warning names it, in the order of the names",
			file: "nosuchsection:\n  a: 1\nagent:\n  nosuchkey: 1\n  max_job: 2\n",
			want: []string{"agent.max_job", "agent.nosuchkey", "nosuchsection.a"},
		},
		{
			name: "when a key is under one of the type map, osapi has it",
			file: "agent:\n  labels:\n    group: web\n",
		},
		{
			name: "when a section is empty, osapi has it",
			file: "agent:\n",
		},
		{
			name: "when the file is not YAML, there is no warning: Check reports it",
			file: "agent: [",
		},
		{
			name: "when there is no file, there is no warning",
			none: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			path := ""
			if !tc.none {
				path = filepath.Join(s.T().TempDir(), "osapi.yaml")
				s.Require().NoError(os.WriteFile(path, []byte(tc.file), 0o600))
			}
			var log bytes.Buffer

			config.WarnUnknown(slog.New(slog.NewTextHandler(&log, nil)), path)

			got := config.Unknown(path)
			s.Require().Len(got, len(tc.want))
			for i, p := range got {
				s.Equal(config.RuleKey, p.Rule)
				s.Equal(tc.want[i], p.Key)
				s.Equal("osapi has no key "+p.Key, p.Message)
				s.Contains(
					log.String(),
					"key="+p.Key+" config_file="+path+" fix=\"Correct the name",
				)
			}
			s.Equal(len(tc.want), strings.Count(log.String(), "level=WARN"))
		})
	}
}

func TestUnknownPublicTestSuite(t *testing.T) {
	suite.Run(t, new(UnknownPublicTestSuite))
}
