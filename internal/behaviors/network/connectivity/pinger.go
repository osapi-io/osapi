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

package connectivity

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

const (
	// count is how many echo requests a ping sends.
	count = 3
	// wait is how long a ping waits for the reply to each request.
	wait = 2 * time.Second
)

// pinger sends ICMP echo requests on an ICMP datagram socket, as the agent:
// no root, no broker and no program. Linux gives such a socket to each
// group in net.ipv4.ping_group_range.
type pinger struct {
	listen func(network string) (net.PacketConn, error)
	now    func() time.Time
}

// newPinger is the provider on each Linux host.
func newPinger(
	h behavior.Host,
) (Provider, error) {
	return &pinger{listen: h.ListenICMP, now: h.Time}, nil
}

// Ping sends count echo requests to address, each after the reply to the
// last or after its wait, and waits wait for the reply to each. A request with no reply is lost: a host that
// does not answer is a result with 100% loss, not an error. It is an error
// when the agent cannot open the socket, or cannot send.
func (p *pinger) Ping(
	ctx context.Context,
	address string,
) (PingResult, error) {
	ip := net.ParseIP(address)
	if ip == nil {
		return PingResult{}, fmt.Errorf("ping %s: not an IP address", address)
	}
	network, proto := "udp4", 1
	request, reply := icmp.Type(ipv4.ICMPTypeEcho), icmp.Type(ipv4.ICMPTypeEchoReply)
	if ip.To4() == nil {
		network, proto = "udp6", 58
		request, reply = ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply
	}
	if p.listen == nil {
		return PingResult{}, fmt.Errorf("ping %s: the host has no ICMP socket", address)
	}
	conn, err := p.listen(network)
	if err != nil {
		return PingResult{}, fmt.Errorf("ping %s: open an ICMP datagram socket: %w; on "+
			"Linux, the group of the agent must be in net.ipv4.ping_group_range", address, err)
	}
	//nolint:errcheck // a close of a socket that is done has nothing to tell
	defer func() { _ = conn.Close() }()

	r := PingResult{PacketsSent: count}
	var rtts []time.Duration
	for seq := 1; seq <= count && ctx.Err() == nil; seq++ {
		rtt, ok, err := p.echo(ctx, conn, &net.UDPAddr{IP: ip}, proto, request, reply, seq)
		if err != nil {
			return PingResult{}, fmt.Errorf("ping %s: %w", address, err)
		}
		if ok {
			rtts = append(rtts, rtt)
		}
	}
	if err := ctx.Err(); err != nil {
		return PingResult{}, fmt.Errorf("ping %s: %w", address, err)
	}
	r.PacketsReceived = len(rtts)
	r.PacketLoss = float64(count-len(rtts)) * 100 / count
	if len(rtts) > 0 {
		lo, hi, sum := rtts[0], rtts[0], time.Duration(0)
		for _, d := range rtts {
			lo, hi, sum = min(lo, d), max(hi, d), sum+d
		}
		r.MinRTT, r.AvgRTT, r.MaxRTT = millis(lo), millis(sum/time.Duration(len(rtts))), millis(hi)
	}

	return r, nil
}

// echo sends the echo request seq to addr, and waits for its reply until
// wait passes or ctx ends. ok is false when no reply came back. The kernel
// sets the identifier of the request and gives the socket only the replies
// to its own requests, so echo matches a reply by its sequence only.
func (p *pinger) echo(
	ctx context.Context,
	conn net.PacketConn,
	addr net.Addr,
	proto int,
	request icmp.Type,
	reply icmp.Type,
	seq int,
) (time.Duration, bool, error) {
	//nolint:errcheck // an echo message of the ICMP types marshals with no error
	msg, _ := (&icmp.Message{
		Type: request,
		Body: &icmp.Echo{Seq: seq, Data: []byte("osapi connectivity ping")},
	}).Marshal(nil)
	start := p.now()
	deadline := start.Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := conn.SetReadDeadline(deadline); err != nil {
		return 0, false, err
	}
	if _, err := conn.WriteTo(msg, addr); err != nil {
		return 0, false, fmt.Errorf("send the echo request: %w", err)
	}
	buf := make([]byte, 1500)
	for {
		n, _, err := conn.ReadFrom(buf)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return 0, false, nil
		}
		if err != nil {
			return 0, false, fmt.Errorf("read the echo reply: %w", err)
		}
		// A reply to an earlier request, or another message, is not this one.
		m, err := icmp.ParseMessage(proto, buf[:n])
		if e, ok := echoOf(m, err); ok && m.Type == reply && e.Seq == seq {
			return p.now().Sub(start), true, nil
		}
	}
}

// echoOf is the echo body of m, when m parsed and is an echo message.
func echoOf(
	m *icmp.Message,
	err error,
) (*icmp.Echo, bool) {
	if err != nil {
		return nil, false
	}
	e, ok := m.Body.(*icmp.Echo)

	return e, ok
}

// millis is a time in milliseconds with two decimals, such as 14.64ms.
func millis(
	d time.Duration,
) string {
	return strconv.FormatFloat(float64(d)/float64(time.Millisecond), 'f', 2, 64) + "ms"
}
