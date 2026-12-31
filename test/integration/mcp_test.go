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
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// MCPSuite connects an MCP client to /mcp of the controller: it lists the
// tools of a read token, and calls a read, the writes of a directory and a
// refusal as the API requests of the calls.
type MCPSuite struct {
	suite.Suite
}

// bearer gives each request of an MCP client the header of token.
type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(
	r *http.Request,
) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b.token != "" {
		r.Header.Set("Authorization", "Bearer "+b.token)
	}

	return b.next.RoundTrip(r)
}

// connect is a session of an MCP client with /mcp of base, with tok.
func (s *MCPSuite) connect(
	base string,
	tok string,
	hc *http.Client,
) (*mcp.ClientSession, error) {
	hc.Transport = bearer{token: tok, next: hc.Transport}
	client := mcp.NewClient(&mcp.Implementation{Name: "osapi-integration", Version: "1"}, nil)

	return client.Connect(s.T().Context(), &mcp.StreamableClientTransport{
		Endpoint:   base + "/mcp",
		HTTPClient: hc,
	}, nil)
}

// TestTools: tools/list gives a read token only the tools that read, and a
// request with no token is refused. A deployment, such as the lab, has
// keys of its own, so the suite lists the tools of its own fixture there.
func (s *MCPSuite) TestTools() {
	dir, port := tempDir, apiPort
	if deployment() {
		f := startFixture(s.T(), true)
		dir, port = f.dir, f.apiPort
	}
	base := fmt.Sprintf("https://127.0.0.1:%d", port)
	read, err := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleRead}, "mcp@test", nil, nil)
	s.Require().NoError(err)

	tests := []struct {
		name         string
		token        string
		validateFunc func(tools []*mcp.Tool, err error)
	}{
		{
			name:  "when a read token gets only the tools that read",
			token: read,
			validateFunc: func(tools []*mcp.Tool, err error) {
				s.Require().NoError(err)
				names := map[string]bool{}
				readOnly := true
				for _, t := range tools {
					names[t.Name] = true
					readOnly = readOnly && t.Annotations != nil && t.Annotations.ReadOnlyHint
				}
				s.True(readOnly)
				s.True(names["GetNodeHostname"])
				s.False(names["PostNodeSysctl"])
			},
		},
		{
			name: "when a request with no token is refused",
			validateFunc: func(_ []*mcp.Tool, err error) {
				s.Error(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			hc := apiClientFor(filepath.Join(keyDirOf(dir, "controller"), "api.crt"))
			session, err := s.connect(base, tc.token, hc)
			if err != nil {
				tc.validateFunc(nil, err)

				return
			}
			//nolint:errcheck // the test is done with the session
			defer session.Close()
			var tools []*mcp.Tool
			for t, err := range session.Tools(s.T().Context(), nil) {
				s.Require().NoError(err)
				tools = append(tools, t)
			}
			tc.validateFunc(tools, nil)
		})
	}
}

// mcpDir is the directory that the write tools of TestCall make and
// remove on the target.
const mcpDir = "/var/lib/osapi-int-mcp"

// TestCall: a call of a tool is the API request of its operation, with the
// token of the client, and its result links to the job that it made. The
// test deletes that job. The write tools make a directory on the target,
// which a read shows and a delete removes, and a write with a relative path
// is refused with the rule of its input, as the API refuses it. The rows
// run in order.
func (s *MCPSuite) TestCall() {
	text := func(res *mcp.CallToolResult) string {
		s.Require().NotEmpty(res.Content)
		t, ok := res.Content[0].(*mcp.TextContent)
		s.Require().True(ok)

		return t.Text
	}
	tests := []struct {
		name         string
		tool         string
		args         map[string]any
		write        bool
		validateFunc func(res *mcp.CallToolResult)
	}{
		{
			name: "when a read of the hostname answers for the target",
			tool: "GetNodeHostname",
			args: map[string]any{"hostname": target},
			validateFunc: func(res *mcp.CallToolResult) {
				s.False(res.IsError)
				s.Contains(text(res), `"results"`)
			},
		},
		{
			name:  "when a write tool makes a directory on the target",
			tool:  "PutNodeDirectory",
			args:  map[string]any{"hostname": target, "path": mcpDir, "mode": "0750"},
			write: true,
			validateFunc: func(res *mcp.CallToolResult) {
				s.False(res.IsError)
				s.Contains(text(res), `"changed":true`)
			},
		},
		{
			name:  "when a read tool shows the directory and its mode",
			tool:  "GetNodeDirectory",
			args:  map[string]any{"hostname": target, "path": mcpDir},
			write: true,
			validateFunc: func(res *mcp.CallToolResult) {
				s.False(res.IsError)
				s.Contains(text(res), `"exists":true`)
				s.Contains(text(res), `"mode":"0750"`)
			},
		},
		{
			name:  "when the delete tool removes the directory",
			tool:  "DeleteNodeDirectory",
			args:  map[string]any{"hostname": target, "path": mcpDir},
			write: true,
			validateFunc: func(res *mcp.CallToolResult) {
				s.False(res.IsError)
				s.Contains(text(res), `"changed":true`)
			},
		},
		{
			name: "when a write tool with a relative path is refused with the rule of its input",
			tool: "PutNodeDirectory",
			args: map[string]any{"hostname": target, "path": "var/lib/x", "mode": "0755"},
			validateFunc: func(res *mcp.CallToolResult) {
				s.True(res.IsError)
				s.Contains(text(res), "clean_path")
			},
		},
	}

	// An agent can leave the registry while an earlier suite restarts NATS,
	// as in the run with three NATS servers, and a call then finds no target.
	s.Require().NoError(waitForAgent(60 * time.Second))

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.write {
				skipWrite(s.T())
			}
			session, err := s.connect(controllerURL, token, apiClient())
			s.Require().NoError(err)
			//nolint:errcheck // the test is done with the session
			defer session.Close()
			res, err := session.CallTool(s.T().Context(), &mcp.CallToolParams{
				Name: tc.tool, Arguments: tc.args,
			})
			s.Require().NoError(err)
			for _, c := range res.Content {
				if link, ok := c.(*mcp.ResourceLink); ok {
					s.deleteJob(strings.TrimPrefix(link.URI, "osapi://job/"))
				}
			}
			tc.validateFunc(res)
		})
	}
}

// deleteJob deletes the job with id, which a call made.
func (s *MCPSuite) deleteJob(
	id string,
) {
	req, err := http.NewRequestWithContext(context.WithoutCancel(s.T().Context()),
		http.MethodDelete, controllerURL+"/api/job/"+id, nil)
	s.Require().NoError(err)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := apiClient().Do(req)
	s.Require().NoError(err)
	//nolint:errcheck // a close of a body that was read has nothing to tell
	defer resp.Body.Close()
	s.Less(resp.StatusCode, http.StatusBadRequest)
}

func TestMCPSuite(t *testing.T) {
	suite.Run(t, new(MCPSuite))
}
