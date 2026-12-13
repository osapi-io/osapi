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

package behaviortest_test

import (
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"

	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
)

type ICMPPublicTestSuite struct {
	suite.Suite
}

func (s *ICMPPublicTestSuite) TestListenEcho() {
	tests := []struct {
		name    string
		network string
		to      string
		request []byte
		// reply is the type of the reply; nil is no reply.
		reply   icmp.Type
		wantErr bool
	}{
		{
			name:    "when the request is to an IPv4 loopback address, it is answered",
			network: "udp4",
			to:      "127.0.0.1",
			reply:   ipv4.ICMPTypeEchoReply,
		},
		{
			name:    "when the request is to an IPv6 loopback address, it is answered",
			network: "udp6",
			to:      "::1",
			reply:   ipv6.ICMPTypeEchoReply,
		},
		{
			name:    "when the request is to another address, nothing answers",
			network: "udp4",
			to:      "192.0.2.1",
		},
		{
			name:    "when the request is not an ICMP message, it is an error",
			network: "udp4",
			to:      "127.0.0.1",
			request: []byte{0x08},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c, err := behaviortest.ExportListenEcho(tc.network)
			s.Require().NoError(err)
			defer func() { s.NoError(c.Close()) }()
			s.NotNil(c.LocalAddr())
			s.NoError(c.SetDeadline(time.Time{}))
			s.NoError(c.SetReadDeadline(time.Time{}))
			s.NoError(c.SetWriteDeadline(time.Time{}))
			var request icmp.Type = ipv4.ICMPTypeEcho
			proto := 1
			if tc.network == "udp6" {
				request, proto = ipv6.ICMPTypeEchoRequest, 58
			}
			msg := tc.request
			if msg == nil {
				msg, err = (&icmp.Message{Type: request, Body: &icmp.Echo{Seq: 7}}).Marshal(nil)
				s.Require().NoError(err)
			}

			_, err = c.WriteTo(msg, &net.UDPAddr{IP: net.ParseIP(tc.to)})

			if tc.wantErr {
				s.Error(err)

				return
			}
			s.Require().NoError(err)
			buf := make([]byte, 64)
			n, _, err := c.ReadFrom(buf)
			if tc.reply == nil {
				s.True(errors.Is(err, os.ErrDeadlineExceeded))

				return
			}
			s.Require().NoError(err)
			m, err := icmp.ParseMessage(proto, buf[:n])
			s.Require().NoError(err)
			s.Equal(tc.reply, m.Type)
			s.Equal(7, m.Body.(*icmp.Echo).Seq)
		})
	}
}

func TestICMPPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ICMPPublicTestSuite))
}
