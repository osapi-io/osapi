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

// Package privileged is the root broker of osapi and its client. The agent
// runs as a user that is not root. It sends each declared call and each
// privileged step of a behavior to the broker over a Unix socket, with a
// Client. The broker, osapi agent privileged serve, runs as root: it checks
// the request against the declarations that it has compiled in, and runs
// it in a transient unit. A step runs as osapi agent privileged run, which
// calls Main and makes the checks of the step again.
package privileged

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// lookup is the step of the behavior.
func lookup(
	behaviorName string,
	stepName string,
) (*behavior.PrivilegedStep, error) {
	b := behavior.Lookup(behaviorName)
	if b == nil {
		return nil, fmt.Errorf("no behavior %s", behaviorName)
	}
	step := b.PrivilegedStep(stepName)
	if step == nil {
		return nil, fmt.Errorf("the behavior %s has no privileged step %s", behaviorName, stepName)
	}

	return step, nil
}

// Main runs the step of the behavior as root: it reads the input from
// stdin, makes the checks of the step, runs it on h with a filesystem that
// writes only the paths of the step, and writes the JSON of the output to
// stdout. It reads no config and no environment. The broker records the
// request.
func Main(
	ctx context.Context,
	behaviorName string,
	stepName string,
	stdin io.Reader,
	stdout io.Writer,
	h host.Host,
) error {
	step, err := lookup(behaviorName, stepName)
	if err != nil {
		return err
	}
	// The client names the behavior and the step in the error that it
	// gives the agent, so the errors here do not.
	in, err := step.Decode(stdin)
	if err != nil {
		return err
	}
	out, err := runStep(ctx, step, h, in)
	if err != nil {
		return err
	}

	return json.NewEncoder(stdout).Encode(out)
}

// runStep runs step on h with no Escalator and a filesystem that writes
// only the paths of the step.
func runStep(
	ctx context.Context,
	step *behavior.PrivilegedStep,
	h host.Host,
	in any,
) (any, error) {
	h.Escalator = nil
	h.FS = Guard(h.FS, step.AllWrites())

	return step.Run(ctx, h, in)
}

// Local is the Escalator of a command that runs as root before a broker
// exists, such as osapi install. It runs each privileged step in this
// process, as the broker runs it in its own: the input goes through JSON,
// the step makes its checks, and its filesystem writes only the paths that
// it declares.
type Local struct {
	// Host is the host of each step.
	Host host.Host
}

// Escalate runs the step of the behavior on the host of l, and gives the
// JSON of its output.
func (l Local) Escalate(
	ctx context.Context,
	behaviorName string,
	stepName string,
	in any,
) ([]byte, error) {
	step, err := lookup(behaviorName, stepName)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	// Decode makes the checks of the step, as the broker does.
	decoded, err := step.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	out, err := runStep(ctx, step, l.Host, decoded)
	if err != nil {
		return nil, err
	}

	return json.Marshal(out)
}
