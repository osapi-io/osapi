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

package agentpolicy

import (
	"context"

	"github.com/osapi-io/osapi/internal/securitypolicy"
)

// Get is the policy of osapi that in names: the SELinux module or the
// AppArmor profile of the agent.
func Get(
	_ context.Context,
	d Deps,
	in GetInput,
) (GetOutput, error) {
	specs, err := d.Collectors()
	if err != nil {
		return GetOutput{}, err
	}
	out := GetOutput{Kind: in.Kind, Name: securitypolicy.Module}
	render := securitypolicy.SELinux
	if in.Kind == "apparmor" {
		out.Name = securitypolicy.Profile
		render = securitypolicy.AppArmor
	}
	out.Policy, err = render(d.Behaviors(), specs, d.Agent())
	if err != nil {
		return GetOutput{}, err
	}

	return out, nil
}

// Status is the mode of SELinux and of AppArmor on this host, and whether
// each has the policy of osapi: the module in the store of SELinux, and the
// profile of the agent in the kernel.
func Status(
	ctx context.Context,
	d Deps,
	_ StatusInput,
) (StatusOutput, error) {
	out := StatusOutput{
		SELinux: securitypolicy.Mode(ctx, d.FS), Module: securitypolicy.Module,
		AppArmor: securitypolicy.Absent, Profile: securitypolicy.Profile,
	}
	if out.SELinux != securitypolicy.Absent {
		loaded, err := securitypolicy.Loaded(ctx, d.FS)
		if err != nil {
			return out, err
		}
		out.Loaded = loaded
	}
	if securitypolicy.AppArmorEnabled(ctx, d.FS) {
		out.AppArmor = "enabled"
		loaded, err := securitypolicy.ProfileLoaded(ctx, d.FS)
		if err != nil {
			return out, err
		}
		out.ProfileLoaded = loaded
	}

	return out, nil
}
