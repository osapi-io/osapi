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

package power

import (
	"context"
	"fmt"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// minDelayMinutes is the least delay before the host goes down: the agent
// writes the job's result, and the controller answers, before it does.
const minDelayMinutes = 1

// debian runs shutdown on the Debian family.
type debian struct {
	h host.Host
}

// newDebian is the provider on the Debian family.
func newDebian(
	h host.Host,
) (Provider, error) {
	// A container shares its host's kernel, and stopping it is not the
	// agent's to do.
	if h.Container {
		return nil, behavior.ErrUnsupported
	}

	return &debian{h: h}, nil
}

// Reboot runs shutdown -r +N, as root in the step shutdown.
func (d *debian) Reboot(
	ctx context.Context,
	in Input,
) (Result, error) {
	return d.run(ctx, "reboot", in)
}

// Shutdown runs shutdown -h +N, as root in the step shutdown.
func (d *debian) Shutdown(
	ctx context.Context,
	in Input,
) (Result, error) {
	return d.run(ctx, "shutdown", in)
}

// run runs the step shutdown for action after the delay in whole minutes,
// at least one, with the message.
func (d *debian) run(
	ctx context.Context,
	action string,
	in Input,
) (Result, error) {
	minutes := max(in.Delay/60, minDelayMinutes)
	if _, err := host.Escalate[struct{}](ctx, d.h, Name, "shutdown",
		StepInput{Action: action, Minutes: minutes, Message: in.Message}); err != nil {
		return Result{}, fmt.Errorf("power: %s: %w", action, err)
	}

	return Result{Action: action, Delay: minutes * 60, Changed: true}, nil
}
