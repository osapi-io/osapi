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

package privileged

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/osapi-io/osapi/internal/behavior"
)

// Client sends the declared calls and the privileged steps of the agent to
// the root broker. It is the Root and the Escalator of the agent's host.
type Client struct {
	// Platform is the platform of the host.
	Platform behavior.PlatformName
	// Socket is the path of the socket of the broker.
	Socket string
}

// NewClient is the Client of an agent on platform, with the socket of the
// platform.
func NewClient(
	platform behavior.PlatformName,
) *Client {
	return &Client{Platform: platform, Socket: Socket(platform)}
}

// RunRoot runs program with args and stdin as root, as the declared call of
// the behavior, or of a behavior that it uses, that matches them. The
// requester is the behavior whose method runs in ctx, or the behavior when
// none runs. The agent finds the call among those that the requester
// grants; the broker checks it again.
func (c *Client) RunRoot(
	ctx context.Context,
	behaviorName string,
	program string,
	args []string,
	stdin string,
) (string, string, int, error) {
	b := behavior.Lookup(behaviorName)
	if b == nil {
		return "", "", 0, fmt.Errorf("no behavior %s", behaviorName)
	}
	requester := requesterOf(ctx, b)
	owners := map[string]bool{}
	for _, g := range b.GrantedCalls(c.Platform) {
		owners[g.Owner] = true
	}
	index := -1
	for i, g := range requester.GrantedCalls(c.Platform) {
		if owners[g.Owner] && g.Call.Program == program && g.Call.Matches(args) &&
			(stdin == "" || g.Call.ReadsStdin) {
			index = i

			break
		}
	}
	if index < 0 {
		return "", "", 0, fmt.Errorf("%q: no declared call of %s that %s grants matches it",
			strings.Join(append([]string{program}, args...), " "), behaviorName,
			requester.Name)
	}
	if args == nil {
		args = []string{}
	}
	owner := requester.GrantedCalls(c.Platform)[index].Owner
	resp, err := c.Do(ctx, Request{
		Requester: requester.Name, Owner: owner, Call: &index, Args: args, Stdin: stdin,
	})
	if err != nil {
		return "", "", 0, err
	}
	if resp.Truncated {
		resp.Stderr += TruncatedMark
	}

	return resp.Stdout, resp.Stderr, resp.Exit, nil
}

// TruncatedMark ends the standard error of a call whose output the broker
// cut at MaxOutput bytes.
var TruncatedMark = fmt.Sprintf("\n[osapi: the output is longer than %d bytes; the "+
	"broker dropped the rest]\n", MaxOutput)

// Escalate runs the step of the behavior with in, and gives the JSON of its
// output. The requester is the behavior whose method runs in ctx, or the
// behavior when none runs.
func (c *Client) Escalate(
	ctx context.Context,
	behaviorName string,
	step string,
	in any,
) ([]byte, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return nil, fmt.Errorf("encode the input of %s %s: %w", behaviorName, step, err)
	}
	requester := behavior.RequesterOf(ctx)
	if requester == "" {
		requester = behaviorName
	}
	resp, err := c.Do(ctx, Request{
		Requester: requester, Owner: behaviorName, Step: step, Input: data,
	})
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", behaviorName, step, err)
	}
	if resp.Exit != 0 {
		return nil, fmt.Errorf("%s %s: %s", behaviorName, step, strings.TrimSpace(resp.Stderr))
	}

	return resp.Output, nil
}

// Ping asks the broker whether it answers, with the declarations of the
// agent.
func (c *Client) Ping(
	ctx context.Context,
) error {
	_, err := c.Do(ctx, Request{})

	return err
}

// requesterOf is the behavior whose method runs in ctx, or b when none
// runs, or when ctx names no registered behavior.
func requesterOf(
	ctx context.Context,
	b *behavior.Behavior,
) *behavior.Behavior {
	if r := behavior.Lookup(behavior.RequesterOf(ctx)); r != nil {
		return r
	}

	return b
}

// Do sends req to the broker, with the hash of the declarations, and reads
// its response, in a span named for what it runs. A response that refuses
// or fails is the error.
func (c *Client) Do(
	ctx context.Context,
	req Request,
) (resp Response, err error) {
	ctx, span := c.startSpan(ctx, req)
	defer func() { endSpan(span, resp, err) }()

	return c.do(ctx, req)
}

// do is Do, with no span.
func (c *Client) do(
	ctx context.Context,
	req Request,
) (Response, error) {
	req.Hash = behavior.DeclarationsHash()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", c.Socket)
	if err != nil {
		return Response{}, fmt.Errorf("the root broker does not answer at %s: %w", c.Socket,
			err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	// One line of JSON. The connection stays open until the response:
	// closing it stops the call or the step.
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return Response{}, fmt.Errorf("send the request: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(conn, MaxResponse))
	if err != nil {
		return Response{}, fmt.Errorf("read the response: %w", err)
	}
	var resp Response
	if err := json.Unmarshal(data, &resp); err != nil {
		return Response{}, fmt.Errorf("decode the response: %w", err)
	}
	if resp.Error != "" {
		return resp, errors.New(resp.Error)
	}

	return resp, nil
}
