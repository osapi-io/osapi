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
	"time"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/directory"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/internal/behaviors/group"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/behaviors/user"
)

// Providers are the providers that the install calls, for a test.
type Providers struct {
	Groups  group.Provider
	Users   user.Provider
	Dirs    directory.Provider
	Files   file.Provider
	Units   service.Provider
	Sysctls sysctl.Provider
	Exec    host.Exec
	// Later is true when the agent of the host runs the install.
	Later bool
}

// NewLinux is the provider with p, fs and the clock now.
func NewLinux(
	p Providers,
	fs avfs.VFS,
	now func() time.Time,
) Provider {
	return &linux{
		groups: p.Groups, users: p.Users, dirs: p.Dirs, files: p.Files, units: p.Units,
		sysctls: p.Sysctls, exec: p.Exec, fs: fs, now: now, later: p.Later,
	}
}

// SetWaitFor sets how long the install waits for NATS, and returns a
// function that puts it back.
func SetWaitFor(
	d time.Duration,
) func() {
	old := waitFor
	waitFor = d

	return func() { waitFor = old }
}

// SetExecutable sets the path of the binary that runs, and returns a
// function that puts it back.
func SetExecutable(
	fn func() (string, error),
) func() {
	old := executable
	executable = fn

	return func() { executable = old }
}

// SetReadFile sets the reader of the credentials of NATS, and returns a
// function that puts it back.
func SetReadFile(
	fn func(ctx context.Context, dir string, name string) ([]byte, error),
) func() {
	old := readFile
	readFile = fn

	return func() { readFile = old }
}

// ControllerConfigBody is the body of the config of the controller, with
// the tracing of in, for a test.
func ControllerConfigBody(
	creds bool,
	url string,
	in UpdateInput,
) string {
	return string(controllerConfig(creds, url, in.tracing()).body)
}

// NATSConfigBody is the body of the config of NATS, with the tracing of in,
// for a test.
func NATSConfigBody(
	url string,
	in UpdateInput,
) string {
	return string(natsConfig(url, in.tracing()).body)
}

// AgentConfigBody is the body of the config of an agent, with the tracing
// of in, for a test.
func AgentConfigBody(
	join string,
	labels map[string]string,
	in UpdateInput,
) string {
	return string(agentConfig(join, labels, in.tracing()).body)
}

// SetPolicyText sets the SELinux module of osapi and the AppArmor
// profile of the agent, and returns a function
// that puts it back.
func SetPolicyText(
	fn func() (string, error),
) func() {
	old, oldProfile := policyText, profileText
	policyText, profileText = fn, fn

	return func() { policyText, profileText = old, oldProfile }
}

// StageDir is where the install puts the new SELinux module while semodule
// loads it, for a test.
var StageDir = stageDir

// SetSpecs sets the collectors of the binary, and returns a function that
// puts them back.
func SetSpecs(
	fn func() ([]collectors.Spec, error),
) func() {
	old := specsOf
	specsOf = fn

	return func() { specsOf = old }
}
