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

package install

import (
	"context"

	"github.com/osapi-io/osapi/internal/behavior/host"
)

// served is the provider of install on a Linux host. Each method runs the
// chain of the install as root, in its privileged step: through the root
// broker on a host with an agent, or in this process for osapi install,
// whose host runs each step in it.
type served struct {
	h host.Host
}

// newLinux is the provider on a Linux host.
func newLinux(
	h host.Host,
) (Provider, error) {
	return served{h: h}, nil
}

// Install runs the chain of in in the step install.
func (p served) Install(
	ctx context.Context,
	in UpdateInput,
) (Result, error) {
	return host.Escalate[Result](ctx, p.h, name, stepInstall, stepInputOf(in))
}

// Plan runs the plan of in in the read step plan.
func (p served) Plan(
	ctx context.Context,
	in GetInput,
) (Result, error) {
	return host.Escalate[Result](ctx, p.h, name, stepPlan, PlanStepInput{
		Components: names(in.Components), Privileged: in.Privileged,
		Restart: in.Restart, URL: in.URL,
	})
}

// Uninstall runs the removal of in in the step uninstall.
func (p served) Uninstall(
	ctx context.Context,
	in DeleteInput,
) (Result, error) {
	return host.Escalate[Result](ctx, p.h, name, stepUninstall, UninstallStepInput{
		Components: names(in.Components), Purge: in.Purge,
	})
}
