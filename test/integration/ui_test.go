//go:build integration && ui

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
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// UIFlowsSuite runs the flow tests of the UI, ui/flows, in a browser against
// the suite's own controller, which serves the UI that its binary embeds. The
// build tag ui keeps it out of each run of runs.txt: just react-flows builds
// the UI, then runs only this suite.
type UIFlowsSuite struct {
	suite.Suite
}

func TestUIFlowsSuite(t *testing.T) {
	suite.Run(t, new(UIFlowsSuite))
}

// TestFlows runs Playwright with the URL of the controller, a token of the
// role admin and one of the role read, and the host of the suite's agent.
func (s *UIFlowsSuite) TestFlows() {
	read, err := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleRead}, "ui-flows@test", nil, nil)
	s.Require().NoError(err)

	stdout, stderr, code := runCLI("client", "agent", "list", "--json")
	s.Require().Zero(code, stderr)
	var agents struct {
		Items []struct {
			Hostname string `json:"hostname"`
		} `json:"items"`
	}
	s.Require().NoError(parseJSON(stdout, &agents))
	s.Require().NotEmpty(agents.Items)

	cmd := exec.Command("bun", "x", "playwright", "test")
	cmd.Dir = filepath.Join(repoRoot(), "ui")
	cmd.Env = append(os.Environ(),
		"FLOWS_URL="+controllerURL,
		"FLOWS_ADMIN_TOKEN="+token,
		"FLOWS_READ_TOKEN="+read,
		"FLOWS_HOST="+agents.Items[0].Hostname,
	)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	s.NoError(cmd.Run(), "the flow tests of the UI failed")
}
