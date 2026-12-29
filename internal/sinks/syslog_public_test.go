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

package sinks_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/sinks"
)

// syslogServer is a syslog receiver over TCP, or TLS with the CA file that
// trusts it. It reads each message with its length before it (octet
// counting).
type syslogServer struct {
	addr   string
	caFile string

	mu       sync.Mutex
	messages []string
}

// newSyslogServer starts a syslogServer, over TLS when withTLS is set, and
// stops it when the test ends.
func newSyslogServer(
	t *testing.T,
	withTLS bool,
) *syslogServer {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &syslogServer{addr: l.Addr().String()}
	if withTLS {
		// The certificate of httptest, which names 127.0.0.1.
		h := newHookServer(t, ok)
		srv.caFile = h.caFile
		l = tls.NewListener(l, &tls.Config{
			Certificates: h.TLS.Certificates, MinVersion: tls.VersionTLS12,
		})
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go srv.read(conn)
		}
	}()

	return srv
}

// read keeps each message of conn until it closes.
func (srv *syslogServer) read(
	conn net.Conn,
) {
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	for {
		size, err := r.ReadString(' ')
		if err != nil {
			return
		}
		n, err := strconv.Atoi(strings.TrimSpace(size))
		if err != nil {
			return
		}
		msg := make([]byte, n)
		if _, err := io.ReadFull(r, msg); err != nil {
			return
		}
		srv.mu.Lock()
		srv.messages = append(srv.messages, string(msg))
		srv.mu.Unlock()
	}
}

// taken are the messages so far.
func (srv *syslogServer) taken() []string {
	srv.mu.Lock()
	defer srv.mu.Unlock()

	return append([]string(nil), srv.messages...)
}

// spec is a syslog sink of srv, named name.
func (srv *syslogServer) spec(
	name string,
) config.AuditSink {
	spec := config.AuditSink{
		Name: name, Type: "syslog", Config: map[string]any{"address": srv.addr},
	}
	if srv.caFile != "" {
		spec.Config["tls"] = map[string]any{"enabled": true, "ca_file": srv.caFile}
	}

	return spec
}

// closedAddress is an address where nothing listens.
func closedAddress(
	t *testing.T,
) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()

	return addr
}

// deafAddress is the address of a server that takes each connection and
// reads nothing from it.
func deafAddress(
	t *testing.T,
) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = conn.Close() })
		}
	}()

	return l.Addr().String()
}

type SyslogPublicTestSuite struct {
	suite.Suite
}

func TestSyslogPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SyslogPublicTestSuite))
}

func (s *SyslogPublicTestSuite) TestSend() {
	at := time.Date(2026, 12, 29, 10, 0, 0, 123456789, time.FixedZone("x", 3600))
	want := []string{
		`<110>1 2026-12-29T09:00:00.123456Z controller-01 osapi - audit - {"id":"a","seq":1}`,
		`<110>1 2026-12-29T09:00:00.123456Z controller-01 osapi - audit - {"id":"b","seq":2}`,
	}
	tests := []struct {
		name     string
		withTLS  bool
		hostname string
		// down sends to an address where nothing listens, and deaf to a
		// server that reads nothing, a large batch.
		down    bool
		deaf    bool
		want    []string
		wantErr string
	}{
		{
			name:     "when the server takes TCP it gets one RFC 5424 message for each entry",
			hostname: "controller-01",
			want:     want,
		},
		{
			name:     "when the sink has tls.enabled the server gets the messages over TLS",
			withTLS:  true,
			hostname: "controller-01",
			want:     want,
		},
		{
			name: "when the controller has no hostname the message has the nil value",
			want: []string{
				`<110>1 2026-12-29T09:00:00.123456Z - osapi - audit - {"id":"a","seq":1}`,
				`<110>1 2026-12-29T09:00:00.123456Z - osapi - audit - {"id":"b","seq":2}`,
			},
		},
		{
			name:     "when the server does not read the send fails at its deadline",
			hostname: "controller-01",
			deaf:     true,
			wantErr:  "send to 127.0.0.1:",
		},
		{
			name:     "when nothing listens at the address the send fails with the address",
			down:     true,
			hostname: "controller-01",
			wantErr:  "connect to 127.0.0.1:",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			srv := newSyslogServer(s.T(), tt.withTLS)
			spec := srv.spec("logs")
			if tt.down {
				spec.Config["address"] = closedAddress(s.T())
			}
			ctx := context.Background()
			entries := []string{`{"id":"a","seq":1}`, `{"id":"b","seq":2}`}
			if tt.deaf {
				spec.Config["address"] = deafAddress(s.T())
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
				defer cancel()
				big := `{"id":"` + strings.Repeat("x", 8<<20) + `"}`
				entries = []string{big, big}
			}
			err := sinks.Send(ctx, spec, nil, tt.hostname, at, entries...)
			if tt.wantErr != "" {
				s.Require().Error(err)
				s.Contains(err.Error(), tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Eventually(func() bool { return len(srv.taken()) == len(tt.want) },
				5*time.Second, 10*time.Millisecond)
			s.Equal(tt.want, srv.taken())
		})
	}
}
