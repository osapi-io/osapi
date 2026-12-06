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

package hostname

import (
	"context"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// Name is the name of the behavior, which its privileged step names.
const Name = "hostname"

// StepInput is the input of the set step.
type StepInput struct {
	Name string `json:"name"`
}

// step is the privileged step set: hostnamectl set-hostname, as root.
func step() *behavior.PrivilegedStep {
	return behavior.Privileged("set", setStep).
		Describe("Set the static hostname with hostnamectl set-hostname").
		Arg("name", `[A-Za-z0-9][A-Za-z0-9.-]{0,252}`).
		Runs("hostnamectl")
}

// setStep sets the static hostname, as root.
func setStep(
	ctx context.Context,
	h host.Host,
	in StepInput,
) (struct{}, error) {
	_, err := h.Exec.RunCmd(ctx, "hostnamectl", []string{"set-hostname", in.Name})

	return struct{}{}, err
}
