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

package installcmd_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/cli/commands/agentcmd"
	"github.com/osapi-io/osapi/internal/cli/commands/controllercmd"
	"github.com/osapi-io/osapi/internal/cli/commands/natsserver"
)

type LayoutPublicTestSuite struct {
	suite.Suite
}

func TestLayoutPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(LayoutPublicTestSuite))
}

// TestDefaults checks that the install makes the directories that each
// component reads by default: a command of the admin, as root, finds each
// with no config.
func (s *LayoutPublicTestSuite) TestDefaults() {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"the store of NATS", install.NATSStoreDir, natsserver.Defaults.Server.StoreDir},
		{"the keys of NATS", install.NATSKeyDir, natsserver.Defaults.Server.KeyDir},
		{"the keys of the controller", install.ControllerKeyDir, controllercmd.Defaults.PKI.KeyDir},
		{"the keys of the agent", install.AgentKeyDir, agentcmd.Defaults.PKI.KeyDir},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.got)
		})
	}
}
