//go:build integration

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
	"bytes"
	"encoding/json"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/suite"
)

// SinkDSLSuite checks the sink DSL on the binary of the suite: osapi dsl
// sink lists the built-in sink types, describes the config block of one,
// prints the DSL and checks each type, with no config file and no
// controller.
type SinkDSLSuite struct {
	suite.Suite
}

func TestSinkDSLSuite(t *testing.T) {
	suite.Run(t, new(SinkDSLSuite))
}

// osapi runs the binary of the suite with args, and is its output and its
// exit code.
func (s *SinkDSLSuite) osapi(
	args ...string,
) (string, string, int) {
	cmd := exec.Command(binaryPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	return exitOf(runTimed(cmd), &stdout, &stderr)
}

func (s *SinkDSLSuite) TestCommands() {
	tests := []struct {
		name         string
		args         []string
		validateFunc func(code int, out map[string]any, stderr string)
	}{
		{
			name: "when the types are listed, each built-in type is an item with what it does",
			args: []string{"dsl", "sink", "list", "--json"},
			validateFunc: func(code int, out map[string]any, _ string) {
				s.Equal(0, code)
				names := map[string]bool{}
				for _, it := range out["items"].([]any) {
					item := it.(map[string]any)
					s.NotEmpty(item["does"])
					names[item["name"].(string)] = true
				}
				s.True(names["webhook"])
				s.True(names["syslog"])
				s.True(names["otlp"])
			},
		},
		{
			name: "when one type is read, each key of its config block has its rules and its doc",
			args: []string{"dsl", "sink", "get", "--name", "webhook", "--json"},
			validateFunc: func(code int, out map[string]any, _ string) {
				s.Equal(0, code)
				keys := map[string]map[string]any{}
				for _, k := range out["keys"].([]any) {
					key := k.(map[string]any)
					s.NotEmpty(key["doc"])
					keys[key["name"].(string)] = key
				}
				s.Equal(true, keys["url"]["required"])
				s.Equal(true, keys["secret"]["required"])
				s.Equal(false, keys["tls.enabled"]["default"])
			},
		},
		{
			name: "when no type has the name, get refuses and names the list",
			args: []string{"dsl", "sink", "get", "--name", "nosuch", "--json"},
			validateFunc: func(code int, _ map[string]any, stderr string) {
				s.NotEqual(0, code)
				s.Contains(stderr, "osapi dsl sink list")
			},
		},
		{
			name: "when the spec is read, its last section is what is not built",
			args: []string{"dsl", "sink", "spec", "get", "--json"},
			validateFunc: func(code int, out map[string]any, _ string) {
				s.Equal(0, code)
				kinds := out["kinds"].([]any)
				s.Equal("not-yet", kinds[len(kinds)-1].(map[string]any)["kind"])
			},
		},
		{
			name: "when the types are checked, each built-in type keeps each rule",
			args: []string{"dsl", "sink", "validate", "--json"},
			validateFunc: func(code int, out map[string]any, _ string) {
				s.Equal(0, code)
				s.Equal(true, out["valid"])
			},
		},
		{
			name: "when the parts of an extension are read, the sink part points to the sink DSL",
			args: []string{"extension", "spec", "get", "--json"},
			validateFunc: func(code int, out map[string]any, _ string) {
				s.Equal(0, code)
				var does string
				for _, k := range out["kinds"].([]any) {
					for _, t := range k.(map[string]any)["terms"].([]any) {
						if term := t.(map[string]any); term["name"] == "sink" {
							does = term["does"].(string)
						}
					}
				}
				s.Contains(does, "osapi dsl sink spec get")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			stdout, stderr, code := s.osapi(tt.args...)
			out := map[string]any{}
			if code == 0 {
				s.Require().NoError(json.Unmarshal([]byte(stdout), &out))
			}
			tt.validateFunc(code, out, stderr)
		})
	}
}
