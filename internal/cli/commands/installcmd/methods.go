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

package installcmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/secret"
)

// ErrNotRoot is the error of a run as a user that is not root: the install
// writes /etc and systemd.
var ErrNotRoot = errors.New("run osapi install and osapi uninstall as root")

// adminToken is the command that makes the first admin token, with the
// config of the controller that the install wrote.
const adminToken = "sudo osapi controller token generate -f " + install.ControllerConfig +
	" --subject admin --roles admin"

// everything is each component, in the order that the install makes them.
var everything = []install.Component{install.NATS, install.Controller, install.Agent}

// Install puts the components on this host as services, or with dry_run
// prints what it would change.
func Install(
	ctx context.Context,
	d Deps,
	in InstallInput,
) (InstallOutput, error) {
	p, bin, err := prepare(d)
	if err != nil {
		return InstallOutput{}, err
	}
	components := everything
	if in.Agent {
		components = []install.Component{install.Agent}
	}
	if in.DryRun {
		r, err := behavior.Call(ctx, install.Behavior, install.Get, p,
			install.GetInput{
				Components: components, Binary: bin, Privileged: in.Privileged,
				Restart: in.Restart, URL: in.URL,
			})

		return output(r, nil), err
	}

	agent := install.UpdateInput{
		Components: []install.Component{install.Agent}, Binary: bin,
		Join: in.Join, Privileged: in.Privileged, Labels: in.Labels,
		Tracing: in.Tracing, TracingTLS: in.TracingTLS,
		TracingServerName: in.TracingServerName, TracingCAFile: in.TracingCAFile,
		Restart: in.Restart,
	}
	if in.Agent {
		r, err := behavior.Call(ctx, install.Behavior, install.Update, p, agent)

		return output(r, nil), err
	}
	servers, err := behavior.Call(ctx, install.Behavior, install.Update, p, install.UpdateInput{
		Components: []install.Component{install.NATS, install.Controller}, Binary: bin,
		Restart: in.Restart, URL: in.URL,
		Tracing: in.Tracing, TracingTLS: in.TracingTLS,
		TracingServerName: in.TracingServerName, TracingCAFile: in.TracingCAFile,
	})
	if err != nil {
		return output(servers, nil), err
	}
	// The agent of this host joins its controller. A host that has the
	// config of the agent keeps it, and its keys.
	if !d.Exists(install.AgentConfig) {
		join, err := d.Join(ctx)
		if err != nil {
			return output(servers, nil), fmt.Errorf("make the join token of the agent: %w", err)
		}
		agent.Join = secret.Value(join)
	}
	r, err := behavior.Call(ctx, install.Behavior, install.Update, p, agent)
	if err != nil {
		return output(servers, &r), err
	}
	out := output(servers, &r)
	out.UI, out.Next = d.UI(), adminToken

	return out, nil
}

// Uninstall stops each component on this host and removes it, and with
// purge its configs and its state.
func Uninstall(
	ctx context.Context,
	d Deps,
	in UninstallInput,
) (UninstallOutput, error) {
	p, _, err := prepare(d)
	if err != nil {
		return UninstallOutput{}, err
	}
	r, err := behavior.Call(ctx, install.Behavior, install.Delete, p,
		install.DeleteInput{Components: everything, Purge: in.Purge})

	return UninstallOutput{Changed: r.Changed, Steps: r.Steps}, err
}

// prepare is the provider and the path of this binary, for a run as root.
func prepare(
	d Deps,
) (install.Provider, string, error) {
	if d.EUID() != 0 {
		return nil, "", ErrNotRoot
	}
	p, err := d.Provider()
	if err != nil {
		return nil, "", err
	}
	bin, err := d.Binary()
	if err != nil {
		return nil, "", fmt.Errorf("find this binary: %w", err)
	}

	return p, bin, nil
}

// output is the output of a and then b.
func output(
	a install.Result,
	b *install.Result,
) InstallOutput {
	out := InstallOutput{Changed: a.Changed, Steps: a.Steps, Restarted: a.Restarted}
	if b != nil {
		out.Changed = out.Changed || b.Changed
		out.Steps = append(out.Steps, b.Steps...)
		out.Restarted = append(out.Restarted, b.Restarted...)
	}
	if out.Restarted == nil {
		out.Restarted = []string{}
	}

	return out
}
