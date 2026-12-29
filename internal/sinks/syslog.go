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

package sinks

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strings"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/pkg/sdk/extension/sink"
)

// syslogPriority is the PRI of each message: the facility log audit (13),
// and the severity informational (6), 13*8+6.
const syslogPriority = 110

// syslogTime is the TIMESTAMP of a message: RFC 3339, in UTC, with six
// digits of the second at most, as RFC 5424 allows.
const syslogTime = "2006-01-02T15:04:05.000000Z07:00"

// SyslogConfig is the config block of a syslog sink.
type SyslogConfig struct {
	// Address is the host and the port of the syslog server.
	Address string `mapstructure:"address" validate:"required,hostname_port" doc:"The host and the port of the syslog server, such as syslog.example.com:6514."`
	// TLS is the TLS of the connection, which the sink uses with enabled.
	TLS config.ClientTLS `mapstructure:"tls" doc:"The TLS of the connection to the syslog server. The sink uses TLS with enabled."`
}

// Syslog sends each entry to a syslog server.
var Syslog = sink.Register(sink.Define(
	"syslog",
	"Sends each entry as one RFC 5424 message to a syslog server, over TCP or TLS.",
	nil,
	openSyslog,
))

// openSyslog is the sender of the syslog sink c: over TLS with
// tls.enabled, else over TCP.
func openSyslog(
	c SyslogConfig,
	env sink.Env,
) (sink.Sender, error) {
	tlsConfig, err := c.TLS.Config()
	if err != nil {
		return sink.Sender{}, err
	}
	if !c.TLS.Enabled {
		tlsConfig = nil
	}
	s := &syslog{address: c.Address, tls: tlsConfig, hostname: env.Hostname}

	return sink.Sender{Destination: c.Address, Send: s.send}, nil
}

// syslog sends each entry to a syslog server as an RFC 5424 message, over
// TCP, or over TLS with tls.
type syslog struct {
	address  string
	tls      *tls.Config
	hostname string
}

// send writes each entry of batch on one connection, each with the length
// before it (octet counting, RFC 6587). Syslog has no answer: a batch that
// the connection takes is delivered.
func (s *syslog) send(
	ctx context.Context,
	batch []sink.Entry,
) error {
	conn, err := s.dial(ctx)
	if err != nil {
		return fmt.Errorf("connect to %s: %w", s.address, err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		//nolint:errcheck // a connection with no deadline fails at the write, or takes it
		_ = conn.SetDeadline(deadline)
	}
	var out bytes.Buffer
	for _, e := range batch {
		msg := s.message(e)
		fmt.Fprintf(&out, "%d %s", len(msg), msg)
	}
	if _, err := conn.Write(out.Bytes()); err != nil {
		return fmt.Errorf("send to %s: %w", s.address, err)
	}

	return nil
}

// dial connects to the server, with TLS when s has it.
func (s *syslog) dial(
	ctx context.Context,
) (net.Conn, error) {
	d := &net.Dialer{}
	if s.tls != nil {
		return (&tls.Dialer{NetDialer: d, Config: s.tls}).DialContext(ctx, "tcp", s.address)
	}

	return d.DialContext(ctx, "tcp", s.address)
}

// message is e as an RFC 5424 message: the PRI and the version, the time
// of the entry, the host of the controller, the app osapi, no process ID,
// the message ID audit, no structured data, and the entry as JSON.
func (s *syslog) message(
	e sink.Entry,
) string {
	host := strings.ReplaceAll(s.hostname, " ", "")
	if host == "" {
		host = "-"
	}

	return fmt.Sprintf("<%d>1 %s %s osapi - audit - %s",
		syslogPriority, e.Time.UTC().Format(syslogTime), host, e.JSON)
}
