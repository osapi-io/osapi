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
package cmd

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/config"
)

// CommandsTestSuite holds that a local command on an agent host, whose
// config file sets no controller, does not try the controller's NATS
// settings for its audit entry. It warned "the change is not in the audit
// log" on each such host (osapi-io/osapi#1552).
type CommandsTestSuite struct {
	suite.Suite

	logs      bytes.Buffer
	oldLogger *slog.Logger
	oldConfig config.Config
	oldInFile func() bool
	oldAudit  time.Duration
}

func (s *CommandsTestSuite) SetupTest() {
	s.logs.Reset()
	s.oldLogger, s.oldConfig, s.oldInFile = logger, appConfig, controllerInFile
	s.oldAudit = localAuditTimeout
	logger = slog.New(slog.NewTextHandler(&s.logs, nil))
	// The controller's NATS settings name a CA file that does not exist, as
	// on an agent host.
	appConfig = config.Config{}
	appConfig.NATS.Audit.Stream = "AUDIT"
	appConfig.NATS.Audit.Subject = "audit"
	appConfig.Controller.NATS.Host = "127.0.0.1"
	appConfig.Controller.NATS.Port = 1
	appConfig.Controller.NATS.TLS.Enabled = true
	appConfig.Controller.NATS.TLS.CAFile = "/no/such/nats.crt"
}

func (s *CommandsTestSuite) TearDownTest() {
	logger, appConfig, controllerInFile = s.oldLogger, s.oldConfig, s.oldInFile
	localAuditTimeout = s.oldAudit
}

func (s *CommandsTestSuite) TestLocalAudit() {
	tests := []struct {
		name   string
		inFile bool
		// setup changes the config of the row.
		setup        func()
		validateFunc func(error, string)
	}{
		{
			name:   "on an agent host it writes nothing, and says why once",
			inFile: false,
			validateFunc: func(err error, logs string) {
				s.NoError(err)
				s.Contains(logs, "an agent host keeps no local audit log")
				s.NotContains(logs, "the change is not in the audit log")
			},
		},
		{
			name:   "with the controller in the file it tries NATS, and warns when it cannot",
			inFile: true,
			validateFunc: func(err error, logs string) {
				s.Error(err)
				s.Contains(logs, "the change is not in the audit log")
			},
		},
		{
			name:   "when NATS accepts and never answers it stops at the timeout",
			inFile: true,
			setup: func() {
				// A server that accepts each connection and writes
				// nothing, as a host cut off from NATS can look.
				l, err := net.Listen("tcp", "127.0.0.1:0")
				s.Require().NoError(err)
				s.T().Cleanup(func() { _ = l.Close() })
				go func() {
					for {
						c, err := l.Accept()
						if err != nil {
							return
						}
						s.T().Cleanup(func() { _ = c.Close() })
					}
				}()
				appConfig.Controller.NATS.TLS.Enabled = false
				appConfig.Controller.NATS.Port = l.Addr().(*net.TCPAddr).Port
				localAuditTimeout = 100 * time.Millisecond
			},
			validateFunc: func(err error, logs string) {
				s.Error(err)
				s.Contains(logs, "the change is not in the audit log")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.logs.Reset()
			controllerInFile = func() bool { return tc.inFile }
			if tc.setup != nil {
				tc.setup()
			}
			start := time.Now()
			err := localAudit(context.Background(), audit.Entry{Action: "key.rotate"})
			tc.validateFunc(err, s.logs.String())
			// nats.go waits 2 s for a server by default: the write stops
			// well before.
			s.Less(time.Since(start), time.Second)
		})
	}
}

func TestCommandsTestSuite(t *testing.T) {
	suite.Run(t, new(CommandsTestSuite))
}
