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
	"io"
	"runtime/debug"
	"time"

	"github.com/avfs/avfs"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/behaviors/directory"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/internal/behaviors/group"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/behaviors/user"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// Providers are the providers that the install calls, for a test.
type Providers struct {
	Groups  group.Provider
	Users   user.Provider
	Dirs    directory.Provider
	Files   file.Provider
	Units   service.Provider
	Sysctls sysctl.Provider
	Exec    behavior.Exec
	// Later is true when the agent of the host runs the install.
	Later bool
	// BuildInfo reads the build info of the binary of an upgrade.
	BuildInfo func(r io.ReaderAt) (*debug.BuildInfo, error)
}

// NewLinux is the provider with p, fs and the clock now, which waits on the
// timer of the system.
func NewLinux(
	p Providers,
	fs avfs.VFS,
	now func() time.Time,
) Provider {
	return &linux{
		groups: p.Groups, users: p.Users, dirs: p.Dirs, files: p.Files, units: p.Units,
		sysctls: p.Sysctls, exec: p.Exec, fs: fs, now: now, after: time.After, later: p.Later,
		buildInfo: p.BuildInfo,
	}
}

// SetCompared gives the plan of p the state of each file of the trust, as
// the step compare gives it to the step plan.
func SetCompared(
	p Provider,
	states map[string]State,
) {
	p.(*linux).compared = states
}

// SetWaitFor sets how long the install waits for NATS.
func SetWaitFor(
	d time.Duration,
) {
	waitFor = d
}

// ResetWaitFor puts back what SetWaitFor replaced.
func ResetWaitFor() {
	waitFor = origWaitFor
}

// SetExecutable sets the path of the binary that runs.
func SetExecutable(
	fn func() (string, error),
) {
	executable = fn
}

// ResetExecutable puts back what SetExecutable replaced.
func ResetExecutable() {
	executable = origExecutable
}

// RunningBinary is the path of the binary that runs the examples.
func RunningBinary() string {
	return runningBinary()
}

// SetReadFile sets the reader of the credentials of NATS.
func SetReadFile(
	fn func(ctx context.Context, dir string, name string) ([]byte, error),
) {
	readFile = fn
}

// ResetReadFile puts back what SetReadFile replaced.
func ResetReadFile() {
	readFile = origReadFile
}

// ControllerConfigBody is the body of the config of the controller, with
// the tracing of in, for a test.
func ControllerConfigBody(
	creds bool,
	url string,
	in UpdateInput,
) string {
	return string(controllerConfig(creds, url, nil, in.tracing()).body)
}

// NATSConfigBody is the body of the config of NATS, with the tracing of in,
// for a test.
func NATSConfigBody(
	url string,
	in UpdateInput,
) string {
	return string(natsConfig(natsURL(url, nil), in.tracing()).body)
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

// SetPolicyText sets the SELinux module of osapi and the AppArmor profile
// of the agent.
func SetPolicyText(
	fn func() (string, error),
) {
	policyText, profileText = fn, fn
}

// ResetPolicyText puts back what SetPolicyText replaced.
func ResetPolicyText() {
	policyText, profileText = origPolicyText, origProfileText
}

// StageDir is where the install puts the new SELinux module while semodule
// loads it, for a test.
var StageDir = stageDir

// SetSpecs sets the collectors of the binary.
func SetSpecs(
	fn func() ([]collectors.Spec, error),
) {
	specsOf = fn
}

// ResetSpecs puts back what SetSpecs replaced.
func ResetSpecs() {
	specsOf = origSpecsOf
}

// SetHostFacts sets the facts of a limit: the bytes of the memory of the
// host, its cgroup version and its controllers, the version of systemd, or
// err.
func SetHostFacts(
	memory uint64,
	version string,
	controllers []string,
	systemd int,
	err error,
) {
	hostFacts = func(context.Context, source.Sources) (limitFacts, error) {
		return limitFacts{
			memory: memory, version: version, controllers: controllers, systemd: systemd,
		}, err
	}
}

// ResetHostFacts puts back what SetHostFacts replaced.
func ResetHostFacts() {
	hostFacts = origHostFacts
}

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origHostFacts   = hostFacts
	origWaitFor     = waitFor
	origReadFile    = readFile
	origPolicyText  = policyText
	origProfileText = profileText
	origSpecsOf     = specsOf
	origExecutable  = executable
)

// NATSUnit is the unit of NATS with the binary bin, in osapi.slice with no
// limit, as an install of a config with no map writes it on a systemd with
// the namespace of the journal.
func NATSUnit(
	bin string,
) string {
	return string(natsUnits(bin, []string{initsys.SliceLine, initsys.NamespaceLine})[0].body)
}

// ValidRemoteFiles is the rule nats_files, for a test.
var ValidRemoteFiles = validRemoteFiles

// SetMigrations replaces the migrations of the build with ms, and the
// version of the build with v0.4.0. A migration of ms with no package is of
// osapi.
func SetMigrations(
	ms []*migration.Migration,
) {
	// A migration with no package is of osapi, as one of the migrations
	// package is.
	for _, m := range ms {
		if m.By == "" {
			m.By = migration.Module + "/internal/behaviors/install/migrations"
		}
	}
	migrations = func() []*migration.Migration { return ms }
	SetReadBuildInfo(func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{Main: debug.Module{Version: "v0.4.0"}}, true
	})
}

// ResetMigrations puts back what SetMigrations replaced.
func ResetMigrations() {
	migrations = migration.All
	ResetReadBuildInfo()
}

// SetReadBuildInfo replaces debug.ReadBuildInfo, which gives the version of
// the build.
func SetReadBuildInfo(
	fn func() (*debug.BuildInfo, bool),
) {
	readBuildInfo = fn
}

// ResetReadBuildInfo puts back what SetReadBuildInfo replaced.
func ResetReadBuildInfo() {
	readBuildInfo = debug.ReadBuildInfo
}

// BuildVersion is the version of the build that runs, as a row of the
// ledger names it.
var BuildVersion = buildVersion
