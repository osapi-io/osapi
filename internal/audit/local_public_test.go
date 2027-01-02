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

package audit_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/config"
)

// LocalPublicTestSuite holds that a local command on an agent host, whose
// config file sets no controller, does not try the controller's NATS
// settings for its audit entry. It warned "the change is not in the audit
// log" on each such host (osapi-io/osapi#1552).
type LocalPublicTestSuite struct {
	suite.Suite

	// nc is a client of the server that auditNATS runs.
	nc *natsclient.Client
}

func TestLocalPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LocalPublicTestSuite))
}

// lockedBuffer is the log of a row. nats-client logs from the callback
// goroutine of nats.go, such as when its connection closes, while the row
// reads the log.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write appends p to the log, under the lock.
func (b *lockedBuffer) Write(
	p []byte,
) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

// String is the log so far, under the lock.
func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// localConfig is a config whose controller's NATS settings name a CA file
// that does not exist, as on an agent host.
func localConfig() config.Config {
	var c config.Config
	c.NATS.Audit.Stream = "AUDIT"
	c.NATS.Audit.Subject = "audit"
	c.Controller.NATS.URLs = []string{"nats://127.0.0.1:1"}
	c.Controller.NATS.TLS.Enabled = true
	c.Controller.NATS.TLS.CAFile = "/no/such/nats.crt"

	return c
}

// silentNATS is the port of a server that accepts each connection and
// writes nothing, as a host cut off from NATS can look.
func (s *LocalPublicTestSuite) silentNATS() int {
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

	return l.Addr().(*net.TCPAddr).Port
}

// auditNATS runs a NATS server with JetStream and the audit stream, gives
// its port, and keeps a client of it in s.nc.
func (s *LocalPublicTestSuite) auditNATS() int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	port := l.Addr().(*net.TCPAddr).Port
	s.Require().NoError(l.Close())

	ns, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: port, JetStream: true, StoreDir: s.T().TempDir(),
	})
	s.Require().NoError(err)
	ns.Start()
	s.T().Cleanup(ns.Shutdown)
	s.Require().True(ns.ReadyForConnections(5 * time.Second))

	nc := natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
		URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", port)},
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth}, Name: "test",
	})
	s.Require().NoError(nc.Connect(context.Background()))
	s.T().Cleanup(nc.Close)
	s.Require().NoError(nc.StreamCreateOrUpdate(context.Background(), jetstream.StreamConfig{
		Name: "AUDIT", Subjects: []string{"audit.>"}, Storage: jetstream.MemoryStorage,
	}))
	s.nc = nc

	return port
}

func (s *LocalPublicTestSuite) TestWrite() {
	tests := []struct {
		name       string
		controller bool
		// setup changes the config and the timeout of the row.
		setup        func(c *config.Config, timeout *time.Duration)
		validateFunc func(err error, logs string)
	}{
		{
			name:       "on an agent host it writes nothing, and says why once",
			controller: false,
			validateFunc: func(err error, logs string) {
				s.NoError(err)
				s.Contains(logs, "an agent host keeps no local audit log")
				s.NotContains(logs, "the change is not in the audit log")
			},
		},
		{
			name:       "an empty audit stream is the error, and the warning says so",
			controller: true,
			setup: func(c *config.Config, _ *time.Duration) {
				c.NATS.Audit.Stream = ""
			},
			validateFunc: func(err error, logs string) {
				s.ErrorIs(err, audit.ErrNoStream)
				s.Contains(logs, "the change is not in the audit log")
				s.Contains(logs, "nats.audit.stream is empty")
			},
		},
		{
			name:       "with the controller in the file it tries NATS, and warns when it cannot",
			controller: true,
			validateFunc: func(err error, logs string) {
				s.ErrorContains(err, "nats tls")
				s.Contains(logs, "the change is not in the audit log")
				s.Contains(logs, "action=key.rotate")
			},
		},
		{
			name:       "when NATS accepts and never answers it stops at the timeout",
			controller: true,
			setup: func(c *config.Config, timeout *time.Duration) {
				c.Controller.NATS.TLS.Enabled = false
				c.Controller.NATS.URLs = []string{
					fmt.Sprintf("nats://127.0.0.1:%d", s.silentNATS()),
				}
				*timeout = 100 * time.Millisecond
			},
			validateFunc: func(err error, logs string) {
				s.ErrorContains(err, "connect to NATS")
				s.Contains(logs, "the change is not in the audit log")
			},
		},
		{
			name:       "when NATS has the audit stream it writes the entry there",
			controller: true,
			setup: func(c *config.Config, _ *time.Duration) {
				c.Controller.NATS.TLS.Enabled = false
				c.Controller.NATS.URLs = []string{fmt.Sprintf("nats://127.0.0.1:%d", s.auditNATS())}
			},
			validateFunc: func(err error, logs string) {
				s.NoError(err)
				s.NotContains(logs, "the change is not in the audit log")
				msg, err := s.nc.StreamLastMsg(context.Background(), "AUDIT", "audit.e1")
				s.Require().NoError(err)
				s.Contains(string(msg.Data), `"action":"key.rotate"`)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var logs lockedBuffer
			c := localConfig()
			timeout := time.Second
			if tc.setup != nil {
				tc.setup(&c, &timeout)
			}
			start := time.Now()
			err := audit.Local{
				Logger:     slog.New(slog.NewTextHandler(&logs, nil)),
				Config:     c,
				Controller: tc.controller,
				Timeout:    timeout,
			}.Write(context.Background(), audit.Entry{ID: "e1", Action: "key.rotate"})
			tc.validateFunc(err, logs.String())
			// nats.go waits 2 s for a server by default: the write stops
			// well before.
			s.Less(time.Since(start), time.Second)
		})
	}
}
