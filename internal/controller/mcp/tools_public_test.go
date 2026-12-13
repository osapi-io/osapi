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

package mcp_test

import (
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior"
	// Registers each behavior and the endpoint group of each served one.
	_ "github.com/osapi-io/osapi/internal/behaviors/all/gen"
	"github.com/osapi-io/osapi/internal/controller/mcp"
)

type ToolsPublicTestSuite struct {
	suite.Suite
}

func TestToolsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ToolsPublicTestSuite))
}

// byName is the tool of tools with name, or nil.
func byName(
	tools []*mcp.Tool,
	name string,
) *mcp.Tool {
	for _, t := range tools {
		if t.Tool.Name == name {
			return t
		}
	}

	return nil
}

func (s *ToolsPublicTestSuite) TestTools() {
	tests := []struct {
		name         string
		behaviors    []*behavior.Behavior
		validateFunc func(tools []*mcp.Tool, errs []error)
	}{
		{
			name:      "when each operation of each served behavior is a tool",
			behaviors: behavior.All(),
			validateFunc: func(tools []*mcp.Tool, errs []error) {
				s.Empty(errs)
				s.Len(tools, 102)
				for i := 1; i < len(tools); i++ {
					s.Less(tools[i-1].Tool.Name, tools[i].Tool.Name)
				}
			},
		},
		{
			name:      "when a write takes its parameters and its body in one object",
			behaviors: behavior.All(),
			validateFunc: func(tools []*mcp.Tool, _ []error) {
				t := byName(tools, "PostNodeSysctl")
				s.Require().NotNil(t)
				s.Equal("POST", t.Method)
				s.Equal("/api/node/{hostname}/sysctl", t.Path)
				s.Equal(authtoken.Permission("sysctl:write"), t.Permission)
				s.Equal(&sdkmcp.ToolAnnotations{IdempotentHint: true}, t.Tool.Annotations)
				s.Equal("Manage a kernel parameter and apply it", t.Tool.Title)
				s.Contains(t.Tool.Description, "Needs sysctl:write.")
				schema, _ := t.Tool.InputSchema.(map[string]any)
				s.Equal("object", schema["type"])
				s.Equal([]string{"hostname", "key", "value"}, schema["required"])
				props, _ := schema["properties"].(map[string]any)
				s.Contains(props, "hostname")
				s.Contains(props, "key")
				s.NotContains(props["key"], "x-oapi-codegen-extra-tags")
				s.NotEmpty(schema["examples"])
			},
		},
		{
			name:      "when a read has the hint that it changes nothing",
			behaviors: behavior.All(),
			validateFunc: func(tools []*mcp.Tool, _ []error) {
				t := byName(tools, "GetNodeSysctl")
				s.Require().NotNil(t)
				s.Equal(&sdkmcp.ToolAnnotations{ReadOnlyHint: true}, t.Tool.Annotations)
			},
		},
		{
			name:      "when an action and a write that always changes have no hint",
			behaviors: behavior.All(),
			validateFunc: func(tools []*mcp.Tool, _ []error) {
				s.Nil(byName(tools, "PostNodeServiceRestart").Tool.Annotations)
				s.Nil(byName(tools, "PutNodeUserPassword").Tool.Annotations)
			},
		},
		{
			name:      "when an internal behavior has no tool",
			behaviors: []*behavior.Behavior{behavior.Lookup("managedfile")},
			validateFunc: func(tools []*mcp.Tool, errs []error) {
				s.Empty(tools)
				s.Empty(errs)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(mcp.Tools(tc.behaviors))
		})
	}
}
