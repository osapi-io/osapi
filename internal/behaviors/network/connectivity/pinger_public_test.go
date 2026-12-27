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

package connectivity_test

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/network/connectivity"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type PingerPublicTestSuite struct {
	suite.Suite
}

// packetConn is a double of the standard library interface net.PacketConn:
// what the ICMP socket of a test reads, and what its calls fail with.
type packetConn struct {
	v6 bool
	// reads are what ReadFrom gives, in order, before os.ErrDeadlineExceeded.
	// Nil in reads is the reply to the last request.
	reads       [][]byte
	readErr     error
	writeErr    error
	deadlineErr error
	deadlines   []time.Time
	seq         int
	closed      bool
}

func (c *packetConn) ReadFrom(b []byte) (int, net.Addr, error) {
	if c.readErr != nil {
		return 0, nil, c.readErr
	}
	if len(c.reads) == 0 {
		return 0, nil, os.ErrDeadlineExceeded
	}
	r := c.reads[0]
	c.reads = c.reads[1:]
	if r == nil {
		r = reply(c.v6, c.seq)
	}

	return copy(b, r), &net.UDPAddr{}, nil
}

func (c *packetConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	c.seq++

	return len(b), c.writeErr
}

func (c *packetConn) Close() error                     { c.closed = true; return nil }
func (c *packetConn) LocalAddr() net.Addr              { return &net.UDPAddr{} }
func (c *packetConn) SetDeadline(time.Time) error      { return nil }
func (c *packetConn) SetWriteDeadline(time.Time) error { return nil }
func (c *packetConn) SetReadDeadline(t time.Time) error {
	c.deadlines = append(c.deadlines, t)

	return c.deadlineErr
}

// reply is the echo reply to the request seq.
func reply(
	v6 bool,
	seq int,
) []byte {
	var typ icmp.Type = ipv4.ICMPTypeEchoReply
	if v6 {
		typ = ipv6.ICMPTypeEchoReply
	}
	//nolint:errcheck // an echo reply of the ICMP types marshals with no error
	b, _ := (&icmp.Message{Type: typ, Body: &icmp.Echo{Seq: seq}}).Marshal(nil)

	return b
}

func (s *PingerPublicTestSuite) TestPing() {
	// start is in the future, so that a context with a deadline after it
	// has not ended yet.
	start := time.Now().Add(time.Hour).Truncate(time.Second)
	later, cancelLater := context.WithDeadline(context.Background(), start.Add(time.Hour))
	defer cancelLater()
	soon, cancelSoon := context.WithDeadline(context.Background(), start.Add(time.Second))
	defer cancelSoon()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name    string
		ctx     context.Context
		address string
		conn    *packetConn
		listen  error
		noICMP  bool
		want    connectivity.PingResult
		// network is the socket that the ping opens.
		network string
		// deadline is the first read deadline.
		deadline time.Time
		wantErr  string
	}{
		{
			name:     "when an IPv4 address answers each request, it is the round trips",
			address:  "192.0.2.10",
			conn:     &packetConn{reads: [][]byte{nil, nil, nil}},
			network:  "udp4",
			deadline: start.Add(2 * time.Second),
			want: connectivity.PingResult{
				PacketsSent: 3, PacketsReceived: 3,
				MinRTT: "1.00ms", AvgRTT: "2.00ms", MaxRTT: "3.00ms",
			},
		},
		{
			name:    "when an IPv6 address answers, the ping is on udp6",
			address: "2001:db8::1",
			conn:    &packetConn{v6: true, reads: [][]byte{nil, nil, nil}},
			network: "udp6",
			want: connectivity.PingResult{
				PacketsSent: 3, PacketsReceived: 3,
				MinRTT: "1.00ms", AvgRTT: "2.00ms", MaxRTT: "3.00ms",
			},
		},
		{
			name:    "when no reply comes back, it is 100% loss",
			address: "192.0.2.1",
			conn:    &packetConn{},
			network: "udp4",
			want:    connectivity.PingResult{PacketsSent: 3, PacketLoss: 100},
		},
		{
			name:    "when another message comes first, the ping waits for its reply",
			address: "192.0.2.10",
			conn: &packetConn{reads: [][]byte{
				{0xff},
				reply(false, 9),
				reply(true, 1),
				nil,
			}},
			network: "udp4",
			want: connectivity.PingResult{
				PacketsSent: 3, PacketsReceived: 1, PacketLoss: float64(200) / 3,
				MinRTT: "1.00ms", AvgRTT: "1.00ms", MaxRTT: "1.00ms",
			},
		},
		{
			name:     "when the context ends before the wait, the read stops with it",
			ctx:      soon,
			address:  "192.0.2.1",
			conn:     &packetConn{},
			network:  "udp4",
			deadline: start.Add(time.Second),
			want:     connectivity.PingResult{PacketsSent: 3, PacketLoss: 100},
		},
		{
			name:     "when the context ends after the wait, the wait is the deadline",
			ctx:      later,
			address:  "192.0.2.1",
			conn:     &packetConn{},
			network:  "udp4",
			deadline: start.Add(2 * time.Second),
			want:     connectivity.PingResult{PacketsSent: 3, PacketLoss: 100},
		},
		{
			name:    "when the context is canceled, it is the error",
			ctx:     canceled,
			address: "192.0.2.1",
			conn:    &packetConn{},
			network: "udp4",
			wantErr: "ping 192.0.2.1: context canceled",
		},
		{
			name:    "when the address is a name, it is an error",
			address: "example.com",
			wantErr: "ping example.com: not an IP address",
		},
		{
			name:    "when the host has no ICMP socket, it is an error",
			address: "192.0.2.1",
			noICMP:  true,
			wantErr: "ping 192.0.2.1: the host has no ICMP socket",
		},
		{
			name:    "when the socket is refused, the error names the sysctl",
			address: "192.0.2.1",
			listen:  errors.New("socket: permission denied"),
			network: "udp4",
			wantErr: "ping 192.0.2.1: open an ICMP datagram socket: socket: permission " +
				"denied; on Linux, the group of the agent must be in net.ipv4.ping_group_range",
		},
		{
			name:    "when the read deadline cannot be set, it is the error",
			address: "192.0.2.1",
			conn:    &packetConn{deadlineErr: errors.New("closed")},
			network: "udp4",
			wantErr: "ping 192.0.2.1: closed",
		},
		{
			name:    "when the request cannot be sent, it is the error",
			address: "192.0.2.1",
			conn:    &packetConn{writeErr: errors.New("network is unreachable")},
			network: "udp4",
			wantErr: "ping 192.0.2.1: send the echo request: network is unreachable",
		},
		{
			name:    "when the reply cannot be read, it is the error",
			address: "192.0.2.1",
			conn:    &packetConn{readErr: errors.New("connection reset")},
			network: "udp4",
			wantErr: "ping 192.0.2.1: read the echo reply: connection reset",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			// The clock gives the time of each request and of its reply, in
			// turn: the round trips are 1ms, 2ms and 3ms.
			times := []time.Duration{0, 1, 10, 12, 20, 23}
			clock := func() time.Time {
				t := start.Add(times[0] * time.Millisecond)
				times = times[1:]

				return t
			}
			var network string
			h := behavior.Host{Now: clock}
			if !tc.noICMP {
				h.ListenICMP = func(n string) (net.PacketConn, error) {
					network = n
					if tc.listen != nil {
						return nil, tc.listen
					}

					return tc.conn, nil
				}
			}
			p, err := internalbehavior.Lookup(connectivity.Behavior.Name()).
				Provider(internalbehavior.PlatformLinux, h)
			s.Require().NoError(err)
			ctx := tc.ctx
			if ctx == nil {
				ctx = context.Background()
			}

			got, err := p.(connectivity.Provider).Ping(ctx, tc.address)

			s.Equal(tc.network, network)
			if tc.conn != nil && tc.network != "" {
				s.True(tc.conn.closed)
			}
			if !tc.deadline.IsZero() {
				s.Equal(tc.deadline, tc.conn.deadlines[0])
			}
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func TestPingerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PingerPublicTestSuite))
}
