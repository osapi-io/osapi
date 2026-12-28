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

package controller_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	installgen "github.com/osapi-io/osapi/internal/behaviors/install/gen"
	"github.com/osapi-io/osapi/internal/behaviors/schedule"
	"github.com/osapi-io/osapi/internal/controller"
	jobEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/job"
	"github.com/osapi-io/osapi/internal/controller/mocks"
	"github.com/osapi-io/osapi/internal/job"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/provider/node/host"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type LookupsPublicTestSuite struct {
	suite.Suite

	log  *bytes.Buffer
	jobs *jobmocks.MockJobClient
	nc   *mocks.MockFileBuckets
}

func TestLookupsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LookupsPublicTestSuite))
}

// SetupSubTest registers the lookups of a controller with an object store.
func (s *LookupsPublicTestSuite) SetupSubTest() {
	ctrl := gomock.NewController(s.T())
	s.log = &bytes.Buffer{}
	s.jobs = jobmocks.NewMockJobClient(ctrl)
	s.nc = mocks.NewMockFileBuckets(ctrl)
	controller.ExportRegisterTargetValidator(s.jobs)
	controller.ExportRegisterLookups(
		slog.New(slog.NewTextHandler(s.log, nil)), s.jobs, s.nc, "objects")
}

func (s *LookupsPublicTestSuite) TearDownSubTest() {
	validation.RegisterLookup(validation.RuleInstallObject, nil)
	validation.RegisterLookup(validation.RuleIdleComponents, nil)
	validation.RegisterLookup(validation.RuleScheduleCommand, nil)
	validation.RegisterLookup(validation.RuleRetryJob, nil)
	validation.RegisterLookup(validation.RuleHasExtension, nil)
	validation.RegisterHostnameValidator(nil)
	controller.ResetReadBuildInfo()
}

// digestOf is the digest of the object content, as the Object Store gives it.
func digestOf(
	content string,
) string {
	sum := sha256.New()
	_, _ = sum.Write([]byte(content))

	return jetstream.GetObjectDigestValue(sum)
}

// lookupAgents are the hosts of the rows: one of each CPU, one whose CPU is
// not known, and a Mac, which install skips.
func lookupAgents() []job.AgentInfo {
	return []job.AgentInfo{
		{
			MachineID:    "m-1",
			Hostname:     "web-01",
			State:        "Ready",
			Verified:     true,
			Architecture: "x86_64",
			Labels:       map[string]string{"group": "lab"},
		},
		{
			MachineID:    "m-2",
			Hostname:     "web-02",
			State:        "Cordoned",
			Verified:     true,
			Architecture: "aarch64",
		},
		{MachineID: "m-3", Hostname: "web-03", State: "Ready", Verified: true},
		{
			MachineID:    "m-4",
			Hostname:     "mac-01",
			State:        "Ready",
			Verified:     true,
			Architecture: "arm64",
			Labels:       map[string]string{"group": "lab"},
			OSInfo:       &host.Result{Family: "darwin"},
		},
	}
}

// TestInstallObject checks the input of an install, as the Cluster reconciler
// sends it, with the object osapi-1.1.0.
func (s *LookupsPublicTestSuite) TestInstallObject() {
	const osapi = "github.com/osapi-io/osapi"
	info := &jetstream.ObjectInfo{Digest: digestOf("amd64")}
	const unread = "object: the controller could not read the object, or the agents of the " +
		"target: try again (rule install_object)"
	tests := []struct {
		name   string
		target string
		// main is the main package of the object, for linux/amd64.
		main string
		// deps are the modules of the build info of the object.
		deps    []string
		infoErr error
		readErr error
		listErr error
		want    string
		// wantLog is a part of the log.
		wantLog string
	}{
		{
			name:   "when the object is osapi for the CPU of the host, the input is valid",
			target: "m-1", main: osapi,
		},
		{
			name:   "when the CPU of the host is not known, the host checks the binary",
			target: "m-3", main: osapi,
		},
		{
			name:   "when the object is for another CPU, it is refused",
			target: "m-2", main: osapi,
			want: "object: the object osapi-1.1.0 is osapi for linux/amd64, not for linux/arm64, " +
				"the platform of web-02 (rule install_object)",
		},
		{
			name:   "when one host of the target has another CPU, it is refused",
			target: "_all", main: osapi,
			want: "object: the object osapi-1.1.0 is osapi for linux/amd64, not for linux/arm64, " +
				"the platform of web-02 (rule install_object)",
		},
		{
			name:   "when the host with another CPU is a Mac, install skips it",
			target: "group:lab", main: osapi,
		},
		{
			name:   "when the object is not osapi, it is refused for each target",
			target: "m-9",
			want:   "object: the object osapi-1.1.0 is not an osapi binary (rule install_object)",
		},
		{
			name:   "when osapi xbuild built the object, with the osapi module, the input is valid",
			target: "m-1", main: "osapi.invalid/xbuild", deps: []string{osapi},
		},
		{
			name:   "when the main package of xbuild has no osapi module, it is refused",
			target: "m-1",
			main:   "osapi.invalid/xbuild",
			deps:   []string{"github.com/acme/gohai-raid"},
			want:   "object: the object osapi-1.1.0 is not an osapi binary (rule install_object)",
		},
		{
			name:    "when the object does not exist, it is refused",
			target:  "m-1",
			infoErr: jetstream.ErrObjectNotFound,
			want: "object: the object osapi-1.1.0 was not found: osapi client file upload stores " +
				"one (rule install_object)",
		},
		{
			name:   "when the info of the object does not read, it is refused and logged",
			target: "m-1", infoErr: errors.New("nats: timeout"),
			want: unread, wantLog: "nats: timeout",
		},
		{
			name:   "when the object does not read, it is refused and logged",
			target: "m-1", readErr: errors.New("nats: timeout"),
			want: unread, wantLog: "nats: timeout",
		},
		{
			name:   "when the agents do not read, it is refused and logged",
			target: "m-1", main: osapi, listErr: errors.New("nats: no servers"),
			want: unread, wantLog: "nats: no servers",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			controller.SetReadBuildInfo(func(r io.ReaderAt) (*debug.BuildInfo, error) {
				content, err := io.ReadAll(io.NewSectionReader(r, 0, 64))
				s.Require().NoError(err)
				s.Equal("amd64", string(content))

				var deps []*debug.Module
				for _, d := range tc.deps {
					deps = append(deps, &debug.Module{Path: d, Version: "v0.0.0"})
				}

				return &debug.BuildInfo{Path: tc.main, Deps: deps, Settings: []debug.BuildSetting{
					{Key: "GOOS", Value: "linux"}, {Key: "GOARCH", Value: "amd64"},
				}}, nil
			})
			s.jobs.EXPECT().ListAgents(gomock.Any()).AnyTimes().
				DoAndReturn(func(context.Context) ([]job.AgentInfo, error) {
					return lookupAgents(), tc.listErr
				})
			s.nc.EXPECT().ObjectInfo(gomock.Any(), "objects", "osapi-1.1.0").
				Return(info, tc.infoErr).AnyTimes()
			// The controller reads the content one time for the two checks.
			reads := 1
			if tc.infoErr != nil {
				reads = 0
			}
			if tc.readErr != nil {
				reads = 2
			}
			s.nc.EXPECT().ObjectGetBytes(gomock.Any(), "objects", "osapi-1.1.0").
				Return([]byte("amd64"), tc.readErr).Times(reads)

			for range 2 {
				got, _ := validation.Struct(
					validation.WithTarget(context.Background(), tc.target),
					install.UpdateInput{
						Components: []install.Part{install.Agent}, Binary: install.Binary,
						Object: "osapi-1.1.0",
						SHA256: "9e6548b7728b1edb222d88dc4ecc189749e6fa73752949ccc9c0846f365245dc",
					})

				s.Equal(tc.want, got)
			}
			s.Contains(s.log.String(), tc.wantLog)
		})
	}
}

// TestIdleComponents sends the request of an install delete through its
// validate tags, as the route does. NATS runs on web-01 and web-02, where it
// has no machine ID, and a controller on web-02, which was web-03 at its start,
// and on mac-01.
func (s *LookupsPublicTestSuite) TestIdleComponents() {
	const unread = "Body.components: the controller could not read which components run, or the " +
		"agents of the target: try again (rule idle_components)"
	tests := []struct {
		name    string
		target  string
		parts   []install.Part
		runErr  error
		listErr error
		want    string
	}{
		{
			name:   "when only the agent goes, the request is valid on each host",
			target: "_all", parts: []install.Part{install.Agent},
		},
		{
			name:   "when no component of the request runs on the host, the request is valid",
			target: "m-3", parts: []install.Part{install.NATS, install.Controller, install.Agent},
		},
		{
			name:   "when another component runs on the host, the request is valid",
			target: "m-1", parts: []install.Part{install.Controller},
		},
		{
			name:   "when NATS runs on the machine, it is refused",
			target: "m-1", parts: []install.Part{install.NATS},
			want: "Body.components: nats runs on web-01, and this request needs it: run " +
				"sudo osapi uninstall on that host (rule idle_components)",
		},
		{
			name:   "when NATS has no machine ID, the name of its host is refused",
			target: "m-2", parts: []install.Part{install.NATS},
			want: "Body.components: nats runs on web-02, and this request needs it: run " +
				"sudo osapi uninstall on that host (rule idle_components)",
		},
		{
			name:   "when the host took the old name of a controller, the request is valid",
			target: "m-3", parts: []install.Part{install.Controller},
		},
		{
			name:   "when a Mac runs a controller, install skips it",
			target: "m-4", parts: []install.Part{install.Controller},
		},
		{
			name:   "when a controller has a new hostname, its machine is refused",
			target: "m-2", parts: []install.Part{install.Agent, install.Controller},
			want: "Body.components: controller runs on web-02, and this request needs it: run " +
				"sudo osapi uninstall on that host (rule idle_components)",
		},
		{
			name:   "when a component runs on one host of the target, it is refused",
			target: "_all", parts: []install.Part{install.Controller},
			want: "Body.components: controller runs on web-02, and this request needs it: run " +
				"sudo osapi uninstall on that host (rule idle_components)",
		},
		{
			name:   "when the components do not read, it is refused",
			target: "m-3", parts: []install.Part{install.NATS}, runErr: errBoom, want: unread,
		},
		{
			name:   "when the agents do not read, it is refused",
			target: "m-3", parts: []install.Part{install.NATS}, listErr: errBoom, want: unread,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.jobs.EXPECT().ListAgents(gomock.Any()).Return(lookupAgents(), tc.listErr).AnyTimes()
			s.jobs.EXPECT().ListComponents(gomock.Any()).Return([]job.ComponentRegistration{
				{Type: "nats", Hostname: "old-name", MachineID: "m-1"},
				{Type: "nats", Hostname: "web-02"},
				{Type: "controller", Hostname: "web-03", MachineID: "m-2"},
				{Type: "controller", Hostname: "mac-01"},
			}, tc.runErr).AnyTimes()

			got, ok := validation.Struct(context.Background(), installgen.DeleteRequest{
				Hostname: tc.target,
				Body:     installgen.InstallDeleteRequest{Components: tc.parts},
			})

			// The target has a rule of its own, which reads the agents too.
			if _, body, found := strings.Cut(got, "; "); found {
				got = body
			}
			s.Equal(tc.want, got)
			s.Equal(tc.want == "", ok)
		})
	}
}

// extensionRequest is the request of a method of the extension acme.backup,
// with the rules of its target as the behavior generator writes them.
type extensionRequest struct {
	Hostname string `json:"hostname" validate:"required,min=1,valid_target,has_extension=acme.backup"`
}

// TestHasExtension checks the target of a method of the extension
// acme.backup, which the controller has at v0.5.0: one host, and a
// broadcast.
func (s *LookupsPublicTestSuite) TestHasExtension() {
	backup := func(version string) []types.Extension {
		return []types.Extension{{
			Name: "acme.backup", Kind: types.ExtensionBehavior,
			ModuleVersion: version,
		}}
	}
	agent := func(id, hostname string, state types.AgentState, exts []types.Extension) job.AgentInfo {
		return job.AgentInfo{
			MachineID: id, Hostname: hostname, State: state, Verified: true,
			Labels: map[string]string{"group": "backup"}, Extensions: exts,
		}
	}
	fleet := []job.AgentInfo{
		agent("m-1", "web-01", types.AgentReady, backup("v0.5.0")),
		agent("m-2", "web-02", types.AgentCordoned, backup("v0.4.0")),
		agent("m-3", "web-03", types.AgentReady, nil),
	}
	tests := []struct {
		name       string
		target     string
		agents     []job.AgentInfo
		listErr    error
		controller []types.Extension
		want       string
	}{
		{
			name: "when the one host of the target has the extension at the version of the " +
				"controller, the job goes",
			target: "web-01", agents: fleet, controller: backup("v0.5.0"),
		},
		{
			name:   "when the one host of the target does not have the extension, it is refused",
			target: "m-3", agents: fleet, controller: backup("v0.5.0"),
			want: "hostname: acme.backup v0.5.0, the version of the controller, is not on " +
				"web-03, which has none: the controller sends the job of an extension only to " +
				"an agent that has it at its version; target the agents that have it, as osapi " +
				"client extension list shows them (rule has_extension)",
		},
		{
			name: "when a broadcast reaches hosts without the extension at the version, it is " +
				"refused with each of them, also a cordoned one",
			target: "_all", agents: fleet, controller: backup("v0.5.0"),
			want: "hostname: acme.backup v0.5.0, the version of the controller, is not on " +
				"web-02, which has v0.4.0; web-03, which has none: the controller sends the job " +
				"of an extension only to an agent that has it at its version; target the agents " +
				"that have it, as osapi client extension list shows them (rule has_extension)",
		},
		{
			name:   "when each host of a broadcast has the extension at the version, the job goes",
			target: "_all", agents: fleet[:1], controller: backup("v0.5.0"),
		},
		{
			name:   "when the controller does not have the extension, it is refused",
			target: "web-01", agents: fleet,
			want: "hostname: this controller does not have the extension acme.backup " +
				"(rule has_extension)",
		},
		{
			name:   "when the agents do not read, it is refused",
			target: "_all", listErr: errBoom, controller: backup("v0.5.0"),
			want: "hostname: the controller could not read the agents of the target: try again " +
				"(rule has_extension)",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer controller.ResetListExtensions()
			controller.SetListExtensions(tc.controller)
			s.jobs.EXPECT().ListAgents(gomock.Any()).Return(tc.agents, tc.listErr).AnyTimes()

			got, ok := validation.Struct(
				context.Background(),
				extensionRequest{Hostname: tc.target},
			)

			// The target has a rule of its own, which reads the agents too.
			if before, rest, found := strings.Cut(got, "; hostname: "); found &&
				strings.Contains(before, "valid_target") {
				got = "hostname: " + rest
			}
			s.Equal(tc.want, got)
			s.Equal(tc.want == "", ok)
		})
	}
}

func (s *LookupsPublicTestSuite) TestExtensionRefusal() {
	at := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name         string
		denials      []types.ExtensionDenial
		err          error
		controller   []types.Extension
		validateFunc func(why string, err error)
	}{
		{
			name: "when an entry disables the extension at the version of the controller, it " +
				"says who and why",
			denials: []types.ExtensionDenial{
				{Name: "acme.backup", Version: "v0.5.0", Reason: "a bug", By: "alice", At: at},
			},
			controller: []types.Extension{{Name: "acme.backup", ModuleVersion: "v0.5.0"}},
			validateFunc: func(why string, err error) {
				s.Require().NoError(err)
				s.Contains(
					why,
					"the extension acme.backup@v0.5.0 is disabled in the fleet, by alice",
				)
			},
		},
		{
			name: "when the entry is of another version, the extension runs",
			denials: []types.ExtensionDenial{
				{Name: "acme.backup", Version: "v0.4.0", Reason: "a bug", By: "alice", At: at},
			},
			controller: []types.Extension{{Name: "acme.backup", ModuleVersion: "v0.5.0"}},
			validateFunc: func(why string, err error) {
				s.Require().NoError(err)
				s.Empty(why)
			},
		},
		{
			name: "when the controller does not have the extension, an entry of each version " +
				"refuses it",
			denials: []types.ExtensionDenial{{Name: "acme.backup", Reason: "a bug", At: at}},
			validateFunc: func(why string, err error) {
				s.Require().NoError(err)
				s.Contains(why, "the extension acme.backup is disabled")
			},
		},
		{
			name: "when the deny list does not read, it is the error",
			err:  errBoom,
			validateFunc: func(_ string, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer controller.ResetListExtensions()
			controller.SetListExtensions(tc.controller)
			s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(tc.denials, tc.err)

			tc.validateFunc(controller.ExportExtensionRefusal(s.jobs)(context.Background(),
				"acme.backup"))
		})
	}
}

// TestScheduleCommand checks the input of a schedule create whose object is
// backup.cmd.
func (s *LookupsPublicTestSuite) TestScheduleCommand() {
	const unread = "object: the controller could not read the object: try again " +
		"(rule schedule_command)"
	tests := []struct {
		name string
		// given is the content type of the input, and stored the one of the
		// object.
		given   types.ContentType
		stored  types.ContentType
		content string
		size    uint64
		infoErr error
		readErr error
		want    string
	}{
		{
			name:    "when the object is one command, the input is valid",
			content: "/bin/backup --full\n",
			size:    1 << 20,
		},
		{
			name:    "when the object is larger than a command, it is refused",
			content: "/bin/backup --full\n",
			size:    1<<20 + 1,
			want: "object: the object backup.cmd has 1048577 bytes, and a command has at most " +
				"1048576 (rule schedule_command)",
		},
		{
			name:   "when the object is stored as a template, the host checks it",
			stored: types.ContentTemplate, content: "{{ .Vars.command }}\n",
		},
		{
			name:  "when the input makes the object a template, the host checks it",
			given: types.ContentTemplate, content: "{{ .Vars.command }}\n",
		},
		{
			name:    "when the input makes a stored template raw, its command is checked",
			given:   types.ContentRaw,
			stored:  types.ContentTemplate,
			content: "{{ .Vars.command }}\n",
			want: "object: the object backup.cmd: the command of a schedule starts with an absolute " +
				"path: invalid input (rule schedule_command)",
		},
		{
			name:    "when the object is two lines, it is refused",
			content: "/bin/a\n/bin/b\n",
			want: "object: the object backup.cmd: the command of a schedule is one command line: " +
				"invalid input (rule schedule_command)",
		},
		{
			name:    "when the object does not exist, it is refused",
			infoErr: jetstream.ErrObjectNotFound,
			want: "object: the object backup.cmd was not found: osapi client file upload stores " +
				"one (rule schedule_command)",
		},
		{
			name:    "when the info of the object does not read, it is refused",
			infoErr: errBoom, want: unread,
		},
		{name: "when the object does not read, it is refused", readErr: errBoom, want: unread},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			info := &jetstream.ObjectInfo{Size: tc.size}
			if tc.stored != "" {
				info.Headers = nats.Header{
					"Osapi-Content-Type": []string{string(tc.stored)},
				}
			}
			s.nc.EXPECT().ObjectInfo(gomock.Any(), "objects", "backup.cmd").
				Return(info, tc.infoErr).AnyTimes()
			s.nc.EXPECT().ObjectGetBytes(gomock.Any(), "objects", "backup.cmd").
				Return([]byte(tc.content), tc.readErr).AnyTimes()

			for _, in := range []any{
				schedule.CreateInput{
					Name: "backup", Object: "backup.cmd", Schedule: "daily", ContentType: tc.given,
				},
				schedule.UpdateInput{Name: "backup", Object: "backup.cmd", ContentType: tc.given},
			} {
				got, ok := validation.Struct(context.Background(), in)

				s.Equal(tc.want, got)
				s.Equal(tc.want == "", ok)
			}
		})
	}
}

// TestRetryJob checks a retry of a job that gave web-01 the hostname held-01,
// which a different admitted machine has now.
func (s *LookupsPublicTestSuite) TestRetryJob() {
	const id = "550e8400-e29b-41d4-a716-446655440000"
	const unread = "the controller could not read the job: try again (rule retry_job)"
	stored := func(edit func(*job.QueuedJob)) *job.QueuedJob {
		qj := &job.QueuedJob{ID: id, Target: "web-01", Operation: map[string]any{
			"type": "behavior.hostname.update",
			"data": map[string]any{"name": "held-01"},
		}}
		if edit != nil {
			edit(qj)
		}

		return qj
	}
	tests := []struct {
		name   string
		id     string
		target string
		scope  []string
		role   types.Role
		edit   func(*job.QueuedJob)
		getErr error
		want   string
	}{
		{
			name:   "when the stored input is free now, the retry is valid",
			target: "web-01",
			edit:   func(qj *job.QueuedJob) { qj.Operation["data"] = map[string]any{"name": "free-01"} },
		},
		{
			name:   "when a rule refuses the stored input for the target, the target is refused",
			target: "web-01",
			want: "Body.target_hostname: job " + id + ": method update: name: web-01 cannot be " +
				"held-01 (rule free_hostname) (rule retry_job)",
		},
		{
			name: "when the retry has no target, the stored input is checked for _any",
			want: "Body.target_hostname: job " + id + ": method update: name: _any cannot be " +
				"held-01 (rule free_hostname) (rule retry_job)",
		},
		{
			name:   "when the job has no operation data, the ID is refused",
			target: "web-01",
			edit:   func(qj *job.QueuedJob) { qj.Operation = nil },
			want:   "id: job " + id + " has no operation data to run again (rule retry_job)",
		},
		{
			name:   "when the job is not there, the handler answers 404",
			target: "web-01", getErr: job.ErrNotFound,
		},
		{
			name:   "when a scoped token does not see the job, the handler answers 404",
			target: "web-02", scope: []string{"web-02"},
		},
		{
			name:  "when the target is outside the scope of the token, the handler answers 403",
			scope: []string{"web-01"},
			edit:  func(qj *job.QueuedJob) { qj.Operation = nil },
		},
		{
			name:   "when no token can send the operation, the handler answers 403",
			target: "web-01",
			edit:   func(qj *job.QueuedJob) { qj.Operation["type"] = "behavior.nothing.update" },
		},
		{
			name:   "when the token does not have the permission of the operation, the handler answers 403",
			target: "web-01",
			role:   types.RoleRead,
		},
		{
			name:   "when the job holds sealed secrets, the job client answers 409",
			target: "web-01",
			edit:   func(qj *job.QueuedJob) { qj.Operation["sealed_keys"] = map[string]any{"m-1": "key"} },
		},
		{
			name:   "when the target is not valid, only its own rule refuses it",
			target: "web 01!",
			want:   `Body.target_hostname: target agent "web 01!" not found (rule valid_target)`,
		},
		{
			name: "when the ID is not a UUID, only its own rule refuses it",
			id:   "not-a-uuid", target: "web-01",
			want: "id: is not valid (rule uuid)",
		},
		{
			name:   "when the job does not read, it is refused",
			target: "web-01", getErr: errBoom,
			want: "id: " + unread + "; Body.target_hostname: " + unread,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			validation.RegisterHostnameValidator(
				func(_ context.Context, target string, name string) (string, error) {
					if name == "held-01" {
						return target + " cannot be " + name, nil
					}

					return "", nil
				})
			s.jobs.EXPECT().ListAgents(gomock.Any()).Return(lookupAgents(), nil).AnyTimes()
			var qj *job.QueuedJob
			if tc.getErr == nil {
				qj = stored(tc.edit)
			}
			s.jobs.EXPECT().GetJobStatus(gomock.Any(), id).Return(qj, tc.getErr).AnyTimes()
			perms, _ := authtoken.RolePermissions(cmp.Or(tc.role, types.RoleAdmin))
			granted := map[authtoken.Permission]bool{}
			for _, p := range perms {
				granted[p] = true
			}
			ctx := authtoken.WithPermissions(
				authtoken.WithTargets(context.Background(), tc.scope), granted)

			got, ok := validation.Struct(ctx, jobEndpoint.RetryInput{
				ID:   cmp.Or(tc.id, id),
				Body: jobEndpoint.RetryJobRequest{TargetHostname: tc.target},
			})

			s.Equal(tc.want, got)
			s.Equal(tc.want == "", ok)
		})
	}
}

func (s *LookupsPublicTestSuite) TestRegisterLookups() {
	tests := []struct {
		name   string
		bucket string
		want   bool
	}{
		{name: "when the controller has no object store, the host checks the object", want: true},
		{name: "when the controller has an object store, it checks the object", bucket: "objects"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			validation.RegisterLookup(validation.RuleInstallObject, nil)
			s.nc.EXPECT().ObjectInfo(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, jetstream.ErrObjectNotFound).AnyTimes()

			controller.ExportRegisterLookups(
				slog.New(slog.DiscardHandler), s.jobs, s.nc, tc.bucket)

			_, ok := validation.Struct(context.Background(), install.UpdateInput{
				Components: []install.Part{install.Agent}, Binary: install.Binary,
				Object: "osapi-1.1.0",
				SHA256: "9e6548b7728b1edb222d88dc4ecc189749e6fa73752949ccc9c0846f365245dc",
			})
			s.Equal(tc.want, ok)
		})
	}
}
