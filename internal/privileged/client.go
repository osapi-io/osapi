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
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"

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
// broker.
func NewClient(
	platform behavior.PlatformName,
) *Client {
	return &Client{Platform: platform, Socket: Socket}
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
	start := time.Now()
	root := behavior.RootStep{
		Requester: requester.Name, Owner: behaviorName, Name: program,
		Target: strings.Join(args, " "),
	}
	defer func() { recordRoot(ctx, root, start) }()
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
		err := fmt.Errorf("%q: no declared call of %s that %s grants matches it; declare "+
			"it with behavior.Root in %s, with the shape of its arguments, or grant it to "+
			"%s with behavior.UsesCalls",
			strings.Join(append([]string{program}, args...), " "), behaviorName,
			requester.Name, behaviorName, requester.Name)
		root.Error = err.Error()

		return "", "", 0, err
	}
	if args == nil {
		args = []string{}
	}
	owner := requester.GrantedCalls(c.Platform)[index].Owner
	root.Owner = owner
	resp, err := c.Do(ctx, Request{
		Requester: requester.Name, Owner: owner, Call: &index, Args: args, Stdin: stdin,
	})
	if err != nil {
		root.Error = err.Error()

		return "", "", 0, err
	}
	if resp.Exit != 0 {
		root.Error = fmt.Sprintf("exit status %d", resp.Exit)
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
	start := time.Now()
	root := behavior.RootStep{
		Requester: requester, Owner: behaviorName, Name: step,
		Target: stepTarget(behaviorName, step, in),
	}
	defer func() { recordRoot(ctx, root, start) }()
	resp, err := c.Do(ctx, Request{
		Requester: requester, Owner: behaviorName, Step: step, Input: data,
	})
	if err != nil {
		root.Error = err.Error()

		return nil, fmt.Errorf("%s %s: %w", behaviorName, step, err)
	}
	if resp.Exit != 0 {
		root.Error = strings.TrimSpace(resp.Stderr)

		return nil, fmt.Errorf("%s %s: %w", behaviorName, step, withKind(root.Error, resp.Kind))
	}
	root.Output = resp.Output

	return resp.Output, nil
}

// recordRoot adds root, with the time since start, to the chain of the
// method that runs in ctx.
func recordRoot(
	ctx context.Context,
	root behavior.RootStep,
	start time.Time,
) {
	root.Duration = time.Since(start)
	behavior.AddRootStep(ctx, root)
}

// stepTarget is the input of the step of the behavior as its chain record
// shows it: each field as name=value, by name. A secret shows its length, as
// in the journal, and a field of data, such as the content of a file, is left
// out.
func stepTarget(
	behaviorName string,
	step string,
	in any,
) string {
	var s *behavior.PrivilegedStep
	if b := behavior.Lookup(behaviorName); b != nil {
		s = b.PrivilegedStep(step)
	}
	if s == nil {
		return ""
	}
	data := map[string]bool{}
	for _, a := range s.Args {
		data[a.Name] = a.Data
	}
	fields := s.Record(in)
	var names []string
	for name := range fields {
		if !data[name] {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+"="+fields[name])
	}

	return strings.Join(parts, " ")
}

// Ping asks the broker whether it answers, with the declarations of the
// agent, and returns the staging directory that the broker names to each
// step.
func (c *Client) Ping(
	ctx context.Context,
) (string, error) {
	resp, err := c.Do(ctx, Request{})

	return resp.Staging, err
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
	name, attrs := c.spanOf(req)
	ctx, span := otel.Tracer("osapi-privileged").Start(ctx, name, trace.WithAttributes(attrs...))
	defer span.End()
	defer func() { recordSpan(span, resp, err) }()
	req.JobID, req.RequestedBy = behavior.JobOf(ctx)
	req.Traceparent = traceparent(ctx)
	resp, err = c.do(ctx, req)
	brokerSpans(ctx, resp, time.Now())

	return resp, err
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
	// The broker names a kind only for a step that ran and exited, which
	// has no Error.
	if resp.Error != "" {
		return resp, errors.New(resp.Error)
	}

	return resp, nil
}
