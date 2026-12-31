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

package commandtest_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/command/commandtest"
	_ "github.com/osapi-io/osapi/internal/behaviors/network/dns/gen"
	_ "github.com/osapi-io/osapi/internal/behaviors/schedule/gen"
	_ "github.com/osapi-io/osapi/internal/behaviors/sysctl/gen"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/file/gen"
)

type CommandtestPublicTestSuite struct {
	suite.Suite
}

func (s *CommandtestPublicTestSuite) TestSent() {
	upload := filepath.Join(s.T().TempDir(), "app.conf")
	s.Require().NoError(os.WriteFile(upload, []byte("listen 80\n"), 0o600))
	tests := []struct {
		name string
		// before is a command line that runs first, on the same commands.
		before []string
		// beforeBody is the body that before sends.
		beforeBody string
		args       []string
		want       commandtest.Request
	}{
		{
			name: "when a command runs, the request it sends is returned",
			args: []string{
				"node",
				"sysctl",
				"get",
				"--target",
				"server1",
				"--key",
				"vm.swappiness",
			},
			want: commandtest.Request{
				Method: "GET",
				Path:   "/api/node/server1/sysctl/vm.swappiness",
			},
		},
		{
			name: "when a command streams a file, the file is the body",
			args: []string{"file", "upload", "--name", "app.conf", "--file", upload},
			want: commandtest.Request{
				Method: "POST",
				// The client, not the command, hashes the file.
				Path: "/api/file/app.conf?content_type=raw",
				Body: "listen 80\n",
			},
		},
		{
			name: "when the file of a stream does not read, nothing is sent",
			args: []string{"file", "upload", "--name", "app.conf", "--file", filepath.Dir(upload)},
			want: commandtest.Request{},
		},
		{
			name: "when a command line set a list, a bool and a string, the next one does not have them",
			before: []string{
				"node", "dns", "update", "--target", "server1", "--interface-name", "eth0",
				"--servers", "9.9.9.9", "--override-dhcp",
			},
			beforeBody: `{"servers":["9.9.9.9"],"override_dhcp":true}`,
			args: []string{
				"node", "dns", "update", "--target", "server1", "--interface-name", "eth1",
				"--search-domains", "corp.example",
			},
			want: commandtest.Request{
				Method: "PUT",
				Path:   "/api/node/server1/dns/eth1",
				Body:   `{"search_domains":["corp.example"]}`,
			},
		},
		{
			name: "when a command line set a map, the next one does not have it",
			before: []string{
				"node", "schedule", "update", "--target", "server1", "--name", "backup",
				"--vars", "env=prod",
			},
			beforeBody: `{"vars":{"env":"prod"}}`,
			args: []string{
				"node", "schedule", "update", "--target", "server1", "--name", "backup",
				"--schedule", "0 3 * * *",
			},
			want: commandtest.Request{
				Method: "PUT",
				Path:   "/api/node/server1/schedule/backup",
				Body:   `{"schedule":"0 3 * * *"}`,
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.before != nil {
				s.Equal(tc.beforeBody, commandtest.Sent(s.T(), tc.before).Body)
			}
			s.Equal(tc.want, commandtest.Sent(s.T(), tc.args))
		})
	}
}

func TestCommandtestPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CommandtestPublicTestSuite))
}
