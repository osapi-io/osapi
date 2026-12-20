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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"github.com/osapi-io/osapi/internal/atomicfile"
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

// Install runs the chain of in in the step install. With an object that the
// host does not have as its binary, it first writes the object at Staged, for
// the step to check and copy as root, and removes it after the step. On a host
// with a root broker, the agent runs the install, so the step restarts the
// agent later.
func (p served) Install(
	ctx context.Context,
	in UpdateInput,
) (Result, error) {
	si := stepInputOf(in)
	switch {
	case in.Object == "":
	case p.installed(in):
		// With no SHA-256, the step copies no binary.
		si.SHA256 = ""
	default:
		if err := p.stage(ctx, in.Object); err != nil {
			return Result{}, err
		}
		//nolint:errcheck // the next stage writes over a binary that stays
		defer func() { _ = atomicfile.Remove(ctx, p.h.FS, Staged) }()
	}
	si.Later = p.h.Root != nil

	return host.Escalate[Result](ctx, p.h, name, stepInstall, si)
}

// installed is whether the host has the binary of in already. A binary that
// cannot be read is not the one of in: the step checks the object.
func (p served) installed(
	in UpdateInput,
) bool {
	f, err := p.h.FS.Open(in.Binary)
	if err != nil {
		return false
	}
	sum := sha256.New()
	_, err = io.Copy(sum, f)

	return errors.Join(err, f.Close()) == nil && hex.EncodeToString(sum.Sum(nil)) == in.SHA256
}

// stage writes the object at Staged, as the agent. The binary does not go
// in the input of the step, which holds a few KiB.
func (p served) stage(
	ctx context.Context,
	object string,
) error {
	if p.h.Objects == nil {
		return fmt.Errorf("the object %s: this host has no object store", object)
	}
	content, _, err := p.h.Objects.Object(ctx, object)
	if err != nil {
		return err
	}
	if err := p.h.FS.MkdirAll(AgentDir, 0o711); err != nil {
		return err
	}

	return atomicfile.Write(ctx, p.h.FS, Staged, content, 0o600)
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

// Uninstall runs the removal of in in the step uninstall. On a host with a
// root broker, the agent runs it, so the step removes the agent later.
func (p served) Uninstall(
	ctx context.Context,
	in DeleteInput,
) (Result, error) {
	return host.Escalate[Result](ctx, p.h, name, stepUninstall, UninstallStepInput{
		Components: names(in.Components), Purge: in.Purge, Later: p.h.Root != nil,
	})
}
