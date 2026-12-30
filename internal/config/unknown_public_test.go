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

func (s *UnknownPublicTestSuite) TestUnknown() {
	tests := []struct {
		name string
		// file is the content of the file, and none a path with no file.
		file string
		none bool
		want []string
	}{
		{
			name: "when osapi has each key, there is no problem",
			file: "agent:\n  max_jobs: 2\n",
		},
		{
			name: "when osapi does not have a key, its problem names it, in the order of the names",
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
			name: "when the file is not YAML, there is no problem: Check reports it",
			file: "agent: [",
		},
		{
			name: "when there is no file, there is no problem",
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

			s.Equal(tc.want, keysOf(config.Unknown(path)))
		})
	}
}

func (s *UnknownPublicTestSuite) TestUnknownData() {
	tests := []struct {
		name string
		data string
		want []string
	}{
		{name: "when osapi has each key, there is no problem", data: "agent:\n  max_jobs: 2\n"},
		{
			name: "when osapi does not have a key, its problem names it",
			data: "agent:\n  max_job: 2\n",
			want: []string{"agent.max_job"},
		},
		{
			name: "when the data is not YAML, there is no problem: CheckData reports it",
			data: "agent: [",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, keysOf(config.UnknownData([]byte(tc.data))))
		})
	}
}

func (s *UnknownPublicTestSuite) TestWarnUnknown() {
	tests := []struct {
		name         string
		file         string
		validateFunc func(log, path string)
	}{
		{
			name: "when osapi does not have a key, the start warns of it with the fix",
			file: "agent:\n  nosuchkey: 1\n  max_jobs: 2\n",
			validateFunc: func(log, path string) {
				s.Equal(1, strings.Count(log, "level=WARN"))
				s.Contains(
					log,
					"key=agent.nosuchkey config_file="+path+" fix=\"Correct the name",
				)
			},
		},
		{
			name: "when osapi has each key, there is no warning",
			file: "agent:\n  max_jobs: 2\n",
			validateFunc: func(log, _ string) {
				s.Empty(log)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			path := filepath.Join(s.T().TempDir(), "osapi.yaml")
			s.Require().NoError(os.WriteFile(path, []byte(tc.file), 0o600))
			var log bytes.Buffer

			config.WarnUnknown(slog.New(slog.NewTextHandler(&log, nil)), path)

			tc.validateFunc(log.String(), path)
		})
	}
}

// keysOf is the key of each problem, each of the rule key with its message
// and fix, or nil.
func keysOf(
	problems []config.Problem,
) []string {
	var out []string
	for _, p := range problems {
		if p.Rule == config.RuleKey && p.Message == "osapi has no key "+p.Key &&
			strings.HasPrefix(p.Fix, "Correct the name") {
			out = append(out, p.Key)
		}
	}

	return out
}

func TestUnknownPublicTestSuite(t *testing.T) {
	suite.Run(t, new(UnknownPublicTestSuite))
}
