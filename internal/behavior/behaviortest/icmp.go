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

package behaviortest

import (
	"net"
	"os"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

// echoConn is the ICMP socket of the fake host, a double of a standard
// library interface: a loopback address answers each echo request at once,
// and each other address answers none.
type echoConn struct {
	v6      bool
	replies [][]byte
	from    []net.Addr
}

// listenEcho opens the ICMP socket of the fake host for network, udp4 or
// udp6.
func listenEcho(
	network string,
) (net.PacketConn, error) {
	return &echoConn{v6: network == "udp6"}, nil
}

// WriteTo queues the reply to an echo request that b holds, when addr is a
// loopback address.
func (c *echoConn) WriteTo(
	b []byte,
	addr net.Addr,
) (int, error) {
	proto, reply := 1, icmp.Type(ipv4.ICMPTypeEchoReply)
	if c.v6 {
		proto, reply = 58, ipv6.ICMPTypeEchoReply
	}
	m, err := icmp.ParseMessage(proto, b)
	if err != nil {
		return 0, err
	}
	if udp, ok := addr.(*net.UDPAddr); ok && udp.IP.IsLoopback() {
		//nolint:errcheck // an echo reply always marshals
		out, _ := (&icmp.Message{Type: reply, Body: m.Body}).Marshal(nil)
		c.replies = append(c.replies, out)
		c.from = append(c.from, addr)
	}

	return len(b), nil
}

// ReadFrom gives the next queued reply, or the error of a passed deadline
// when there is none.
func (c *echoConn) ReadFrom(
	b []byte,
) (int, net.Addr, error) {
	if len(c.replies) == 0 {
		return 0, nil, os.ErrDeadlineExceeded
	}
	n, from := copy(b, c.replies[0]), c.from[0]
	c.replies, c.from = c.replies[1:], c.from[1:]

	return n, from, nil
}

// Close closes nothing.
func (c *echoConn) Close() error { return nil }

// LocalAddr is the any address.
func (c *echoConn) LocalAddr() net.Addr { return &net.UDPAddr{} }

// SetDeadline sets nothing: the fake host answers at once.
func (c *echoConn) SetDeadline(time.Time) error { return nil }

// SetReadDeadline sets nothing: the fake host answers at once.
func (c *echoConn) SetReadDeadline(time.Time) error { return nil }

// SetWriteDeadline sets nothing: the fake host answers at once.
func (c *echoConn) SetWriteDeadline(time.Time) error { return nil }
