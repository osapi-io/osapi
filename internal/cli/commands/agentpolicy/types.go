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

// GetInput names the policy that get prints.
type GetInput struct {
	Kind string `json:"kind" validate:"required,oneof=selinux apparmor" doc:"The policy: selinux, the module that osapi install loads on Fedora, RHEL and SUSE, or apparmor, the profile of the agent on Debian and Ubuntu" default:"selinux"`
}

// GetOutput is a policy of osapi, which prints as it is.
type GetOutput struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Policy string `json:"policy" render:"body"`
}

// StatusInput is the input of status, which has none.
type StatusInput struct{}

// StatusOutput is the mode of SELinux and of AppArmor on this host, and
// whether each has the policy of osapi.
type StatusOutput struct {
	_             struct{} `title:"Policy"`
	SELinux       string   `               json:"selinux"`
	Module        string   `               json:"module"`
	Loaded        bool     `               json:"loaded"`
	AppArmor      string   `               json:"apparmor"`
	Profile       string   `               json:"profile"`
	ProfileLoaded bool     `               json:"profile_loaded"`
}
