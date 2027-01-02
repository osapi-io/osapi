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
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/provider/localstate"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type StepsTestSuite struct {
	suite.Suite
}

func TestStepsTestSuite(t *testing.T) {
	suite.Run(t, new(StepsTestSuite))
}

func (s *StepsTestSuite) TearDownSubTest() {
	localHost = defaultLocalHost
	executable = os.Executable
}

// TestSteps: the root broker checks each argument of a step against what the
// step declares.
func (s *StepsTestSuite) TestSteps() {
	agent := []string{"agent"}
	tests := []struct {
		name         string
		step         string
		in           any
		validateFunc func(error)
	}{
		{
			name: "when the install names a behavior of an extension, its check passes",
			step: stepInstall,
			in: UpdateStepInput{
				Components: agent, Binary: "/usr/local/bin/osapi",
				Privileged: []string{"install", "sysctl", "acme.hello"},
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the plan names a behavior of an extension, its check passes",
			step: stepPlan,
			in:   PlanStepInput{Components: agent, Privileged: []string{"install", "acme.hello"}},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the plan gets the state of a file of the trust from compare, its " +
				"check passes",
			step: stepPlan,
			in: PlanStepInput{
				Components: agent, Trust: []string{AgentKeyDir + "=same", SignerDir + "=absent"},
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the plan gets a state that compare does not give, the check refuses it",
			step: stepPlan,
			in:   PlanStepInput{Components: agent, Trust: []string{AgentKeyDir + "=c2VjcmV0"}},
			validateFunc: func(err error) {
				s.ErrorContains(err, "trust: the value does not match")
			},
		},
		{
			name: "when compare names the components, its check passes",
			step: stepCompare,
			in:   CompareStepInput{Components: []string{"nats", "controller", "agent"}},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when a name has two dots, the check refuses it",
			step: stepInstall,
			in: UpdateStepInput{
				Components: agent, Binary: "/usr/local/bin/osapi",
				Privileged: []string{"install", "acme.hello.v2"},
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "privileged: the value does not match")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(
				internalbehavior.Lookup(Behavior.Name()).PrivilegedStep(tc.step).Check(tc.in),
			)
		})
	}
}

func (s *StepsTestSuite) TestNeeds() {
	tests := []struct {
		name string
		bs   []*internalbehavior.Behavior
		want []string
	}{
		{
			name: "when a step, a root call and a required behavior need capabilities, each is there",
			bs: []*internalbehavior.Behavior{{
				Steps:     []*internalbehavior.PrivilegedStep{{Caps: []string{"CAP_CHOWN"}}},
				RootCalls: []*internalbehavior.RootCall{{Caps: []string{"CAP_KILL"}}},
				Requires: []*internalbehavior.Behavior{{
					Steps: []*internalbehavior.PrivilegedStep{{Caps: []string{"CAP_FOWNER"}}},
				}},
			}},
			want: []string{"CAP_CHOWN", "CAP_FOWNER", "CAP_KILL", "CAP_MAC_ADMIN"},
		},
		{
			name: "when no behavior needs one, the chain still loads the profile of the agent",
			want: []string{"CAP_MAC_ADMIN"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, needs(tc.bs))
		})
	}
}

// TestTrustWrites: the steps install and uninstall declare the files of the
// trust and the other paths of the install, and no other path. Their unit
// opens the directory of each policy file, and binds no policy file: a
// rename of atomicfile over a bound file fails with EBUSY.
func (s *StepsTestSuite) TestTrustWrites() {
	declared := func(d bool, _ []string) { s.True(d) }
	notDeclared := func(d bool, _ []string) { s.False(d) }
	tests := []struct {
		name         string
		path         string
		validateFunc func(declared bool, unit []string)
	}{
		{
			name: "when it is the keys of the agent", path: AgentKeyDir + "/agent.key",
			validateFunc: declared,
		},
		{
			name: "when it is the credentials of NATS of the controller",
			path: controllerAuth + "/" + controllerCreds, validateFunc: declared,
		},
		{
			name: "when it is the keys of the signer", path: SignerDir + "/signer.key",
			validateFunc: declared,
		},
		{
			name: "when it is the store of NATS", path: NATSStoreDir + "/jetstream",
			validateFunc: declared,
		},
		{
			name: "when it is the enabled list of the broker", path: privileged.EnabledPath,
			validateFunc: declared,
		},
		{name: "when it is the SELinux module", path: PolicyFile, validateFunc: declared},
		{name: "when it is the AppArmor profile", path: ProfileFile, validateFunc: declared},
		{name: "when it is the config of a component", path: NATSConfig, validateFunc: declared},
		{name: "when it is the state of a component", path: BinarySum, validateFunc: declared},
		{name: "when it is the binary", path: Binary, validateFunc: declared},
		{
			name: "when it is a unit", path: initsys.SystemdPath("osapi-agent"),
			validateFunc: declared,
		},
		{
			name: "when it is the socket of the broker",
			path: initsys.SystemdPath("osapi-privileged.socket"), validateFunc: declared,
		},
		{
			name: "when it is a slice", path: initsys.SystemdDir + "/" + initsys.WorkSlice,
			validateFunc: declared,
		},
		{
			name: "when it is the conf of the range of ping",
			path: sysctl.ConfDir + "/osapi-" + pingRange + ".conf", validateFunc: declared,
		},
		{name: "when it is a file of the host", path: "/etc/shadow", validateFunc: notDeclared},
		{
			name: "when it is a binary outside the install", path: "/usr/bin/osapi",
			validateFunc: notDeclared,
		},
		{
			name: "when it is a unit of the host", path: initsys.SystemdPath("sshd"),
			validateFunc: notDeclared,
		},
		{
			name: "when it is a conf of sysctl of the host", path: sysctl.ConfDir + "/99-host.conf",
			validateFunc: notDeclared,
		},
		{
			name: "when the unit opens the directories of the policy files and binds neither",
			validateFunc: func(_ bool, unit []string) {
				s.Contains(unit, "ReadWritePaths=-"+filepath.Dir(ProfileFile))
				s.Contains(unit, "ReadWritePaths=-"+filepath.Dir(PolicyFile))
				s.NotContains(unit, "ReadWritePaths=-"+ProfileFile)
				s.NotContains(unit, "ReadWritePaths=-"+PolicyFile)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := internalbehavior.Lookup(Behavior.Name())
			for _, step := range []string{stepInstall, stepUninstall} {
				st := b.PrivilegedStep(step)
				tc.validateFunc(slices.ContainsFunc(st.WritePaths, func(w string) bool {
					return internalbehavior.MatchWrite(w, tc.path)
				}), b.StepUnit(st))
			}
		})
	}
}

func (s *StepsTestSuite) TestChain() {
	errBoom := errors.New("boom")
	tests := []struct {
		name         string
		h            behavior.Host
		local        func(*slog.Logger, time.Duration) (host.Host, error)
		validateFunc func(l *linux, err error)
	}{
		{
			name: "when the broker gives a host with no state, it gets the local state",
			h: behavior.Host{
				Platform: behavior.PlatformLinux,
				FS:       memfs.New(),
				Logger:   slog.Default(),
			},
			local: func(*slog.Logger, time.Duration) (host.Host, error) {
				fs := memfs.New()

				return host.Host{
					MachineID: func() string { return "m-1" },
					FileState: localstate.New(
						fs,
						localstate.Dir,
					),
					FileStateBucket: "file-state",
				}, nil
			},
			validateFunc: func(l *linux, err error) {
				s.Require().NoError(err)
				s.NotNil(l.files)
				s.NotNil(l.groups)
			},
		},
		{
			name: "when the local host cannot be read, it is the error",
			h: behavior.Host{
				Platform: behavior.PlatformLinux,
				FS:       memfs.New(),
				Logger:   slog.Default(),
			},
			local: func(*slog.Logger, time.Duration) (host.Host, error) { return host.Host{}, errBoom },
			validateFunc: func(_ *linux, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when a behavior of the chain does not build, it is the error",
			h: behavior.Host{
				Platform: "darwin", FS: memfs.New(), Logger: slog.Default(),
				FileState: localstate.New(memfs.New(), localstate.Dir),
			},
			validateFunc: func(_ *linux, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.local != nil {
				localHost = tc.local
			}
			tc.validateFunc(chain(tc.h))
		})
	}
}

func (s *StepsTestSuite) TestStepInputOf() {
	tests := []struct {
		name string
		in   UpdateInput
		want UpdateStepInput
		// record is each secret field as the record of the step install
		// holds it: its length, never its value.
		record map[string]string
	}{
		{
			name: "when each field is set, the step gives back the input",
			in: UpdateInput{
				Components: []Part{Agent}, Binary: "/usr/local/bin/osapi",
				Join: "tls://nats.example.com:4222?token=t", Privileged: []string{"dns"},
				Labels: map[string]string{"group": "web"}, Restart: true,
				URL: "https://ops.example.com", Tracing: "collector.example.com:4317",
				TracingTLS: true, TracingServerName: "collector.example.com",
				TracingCAFile: "/etc/osapi/collector.pem", KeepConfig: true,
			},
			want: UpdateStepInput{
				Components: []string{"agent"}, Binary: "/usr/local/bin/osapi",
				Join: "tls://nats.example.com:4222?token=t", Privileged: []string{"dns"},
				Labels: []string{"group=web"}, Restart: true,
				URL: "https://ops.example.com", Tracing: "collector.example.com:4317",
				TracingTLS: true, TracingServerName: "collector.example.com",
				TracingCAFile: "/etc/osapi/collector.pem", KeepConfig: true,
			},
			record: map[string]string{"join": "(secret, 35 bytes)"},
		},
		{
			name: "when the input is managed, the step gets each label as key=value and each key with its value as JSON",
			in: UpdateInput{
				Components:     []Part{Controller, Agent},
				Binary:         "/usr/local/bin/osapi",
				Labels:         map[string]string{"rack": "r1", "group": "web"},
				Managed:        true,
				NATSKeys:       map[string]any{"nats.server.port": 4222.0},
				ControllerKeys: map[string]any{"controller.api.url": "https://x?a=b"},
				AgentKeys: map[string]any{
					"agent.max_jobs":       8.0,
					"agent.facts.disabled": []any{"docker"},
				},
			},
			want: UpdateStepInput{
				Components: []string{"controller", "agent"}, Binary: "/usr/local/bin/osapi",
				Labels: []string{"group=web", "rack=r1"}, Managed: true,
				NATSKeys:       []string{"nats.server.port=4222"},
				ControllerKeys: []string{`controller.api.url="https://x?a=b"`},
				AgentKeys:      []string{"agent.facts.disabled=[\"docker\"]", "agent.max_jobs=8"},
			},
		},
		{
			name: "when the input has no label and no key, the step gets none",
			in:   UpdateInput{Components: []Part{Agent}, Binary: "/usr/local/bin/osapi"},
			want: UpdateStepInput{Components: []string{"agent"}, Binary: "/usr/local/bin/osapi"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := stepInputOf(tc.in)

			s.Equal(tc.want, got)
			s.Equal(tc.in, got.update())
			record := internalbehavior.Lookup(Behavior.Name()).
				PrivilegedStep(stepInstall).
				Record(got)
			for field, want := range tc.record {
				s.Equal(want, record[field])
			}
		})
	}
}

func (s *StepsTestSuite) TestFromJSON() {
	tests := []struct {
		name string
		text string
		want any
	}{
		{name: "when the text is JSON, it is the value", text: `["docker"]`, want: []any{"docker"}},
		{
			name: "when the text is not JSON, it is the text, which the check of the key refuses",
			text: "many",
			want: "many",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, fromJSON(tc.text))
		})
	}
}

func (s *StepsTestSuite) TestInstallStep() {
	darwin := func() behavior.Host {
		return behavior.Host{
			Platform: "darwin", FS: memfs.New(), Logger: slog.Default(),
			FileState: localstate.New(memfs.New(), localstate.Dir),
		}
	}
	linuxFS := memfs.New()
	tests := []struct {
		name         string
		h            behavior.Host
		in           UpdateStepInput
		validateFunc func(Result, error)
	}{
		{
			name: "when the chain does not build, it is the error and nothing runs",
			h:    darwin(),
			in:   UpdateStepInput{Binary: Binary},
			validateFunc: func(r Result, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
				s.Empty(r.Steps)
			},
		},
		{
			name: "when the step names the binary that runs it, the step goes on to the chain",
			h:    darwin(),
			in:   UpdateStepInput{Binary: s.running()},
			validateFunc: func(_ Result, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
		{
			name: "when the step names another binary, it refuses it and writes no unit",
			h: behavior.Host{
				Platform: "linux", FS: linuxFS, Logger: slog.Default(),
				FileState: localstate.New(memfs.New(), localstate.Dir),
			},
			in: UpdateStepInput{
				Components: []string{"agent"}, Binary: StateDir + "/agent/osapi",
			},
			validateFunc: func(r Result, err error) {
				s.ErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(err, "installs only "+Binary+" or the binary that runs it")
				s.Empty(r.Steps)
				_, err = linuxFS.Stat(initsys.SystemdPath("osapi-agent"))
				s.ErrorIs(err, os.ErrNotExist)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(installStep(context.Background(), tc.h, tc.in))
		})
	}
}

// running is the path of the binary that runs the test.
func (s *StepsTestSuite) running() string {
	bin, err := executable()
	s.Require().NoError(err)

	return bin
}

func (s *StepsTestSuite) TestPlanStep() {
	tests := []struct {
		name         string
		h            behavior.Host
		validateFunc func(Result, error)
	}{
		{
			name: "when the chain does not build, it is the error and nothing is read",
			h: behavior.Host{
				Platform: "darwin", FS: memfs.New(), Logger: slog.Default(),
				FileState: localstate.New(memfs.New(), localstate.Dir),
			},
			validateFunc: func(r Result, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
				s.Empty(r.Steps)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(planStep(context.Background(), tc.h, PlanStepInput{}))
		})
	}
}

func (s *StepsTestSuite) TestUninstallStep() {
	tests := []struct {
		name         string
		platform     behavior.PlatformName
		in           UninstallStepInput
		validateFunc func(r Result, stdin string, err error)
	}{
		{
			name:     "when the chain does not build, it is the error and nothing is removed",
			platform: "darwin",
			validateFunc: func(r Result, stdin string, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
				s.Empty(r.Steps)
				s.Empty(stdin)
			},
		},
		{
			name: "when the agent runs its own uninstall, the timer gets an input that the step " +
				"takes, and that removes the agent at once",
			platform: behavior.PlatformLinux,
			in: UninstallStepInput{
				Components: []string{"controller", "agent"}, Purge: true, Later: true,
			},
			validateFunc: func(r Result, stdin string, err error) {
				s.Require().NoError(err)
				s.True(r.Changed)
				step := internalbehavior.Lookup(Behavior.Name()).PrivilegedStep(stepUninstall)
				in, err := step.Decode(base64.NewDecoder(base64.StdEncoding,
					strings.NewReader(stdin)))
				s.Require().NoError(err)
				s.Require().NoError(step.Check(in))
				s.Equal(UninstallStepInput{
					Components: []string{"controller", "agent"}, Purge: true,
				}, in)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var stdin string
			exec := mocks.NewMockExec(gomock.NewController(s.T()))
			exec.EXPECT().RunCmd(gomock.Any(), "systemd-run", gomock.Any()).AnyTimes().
				DoAndReturn(func(_ context.Context, _ string, args []string) (string, error) {
					for _, a := range args {
						if v, ok := strings.CutPrefix(a, "--property=StandardInputData="); ok {
							stdin = v
						}
					}

					return "", nil
				})
			r, err := uninstallStep(context.Background(), behavior.Host{
				Platform: tc.platform, FS: memfs.New(), Logger: slog.Default(), Exec: exec,
				FileState: localstate.New(memfs.New(), localstate.Dir),
			}, tc.in)
			tc.validateFunc(r, stdin, err)
		})
	}
}

func (s *StepsTestSuite) TestEscalate() {
	tests := []struct {
		name     string
		behavior string
		step     string
		in       any
		wantErr  string
	}{
		{
			name: "when the behavior is not one", behavior: "nosuch", step: "make", in: struct{}{},
			wantErr: "no behavior nosuch",
		},
		{
			name: "when the step is not one", behavior: "directory", step: "nosuch", in: struct{}{},
			wantErr: "the behavior directory has no privileged step nosuch",
		},
		{
			name: "when the input does not marshal", behavior: "directory", step: "stat",
			in: func() {}, wantErr: "unsupported type",
		},
		{
			name:     "when the input is not the input of the step",
			behavior: "directory",
			step:     "stat",
			in:       map[string]any{"path": 5},
			wantErr:  "decode the input",
		},
		{
			name:     "when the step fails, it is the error",
			behavior: "directory",
			step:     "make",
			in: map[string]any{
				"path":  "/srv/a",
				"mode":  0o755,
				"owner": "alice",
				"group": "alice",
			},
			wantErr: "alice",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			h := behavior.Host{FS: memfs.New()}
			_, err := nested{h: &h}.Escalate(context.Background(), tc.behavior, tc.step, tc.in)
			s.ErrorContains(err, tc.wantErr)
		})
	}
}

// linkedBinary is a filesystem whose binary of osapi is a link to a file.
func (s *StepsTestSuite) linkedBinary() avfs.VFS {
	fs := memfs.New()
	s.Require().NoError(fs.MkdirAll("/usr/local/bin", 0o755))
	s.Require().NoError(fs.WriteFile("/srv", []byte("osapi 1.1.0"), 0o755))
	s.Require().NoError(fs.Symlink("/srv", "/usr/local/bin/osapi"))

	return fs
}

func (s *StepsTestSuite) TestServedDirect() {
	tests := []struct {
		name string
		step string
		path string
		// want is the error of a new owner for the file path.
		want error
	}{
		{
			name: "when the step is install, it sets the owner of a path of the install",
			step: stepInstall, path: StateDir + "/a",
		},
		{
			name: "when the step is install, the guard refuses a path that it does not declare",
			step: stepInstall, path: "/usr/bin/a",
			want: privileged.ErrNotDeclared,
		},
		{
			name: "when the step is plan, it writes nothing", step: stepPlan,
			path: StateDir + "/a",
			want: privileged.ErrNotDeclared,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll(filepath.Dir(tc.path), 0o755))
			s.Require().NoError(fs.WriteFile(tc.path, nil, 0o600))
			l, err := served{h: behavior.Host{
				FS: fs, Platform: behavior.PlatformLinux, Logger: slog.Default(),
				FileState: localstate.New(fs, "/state"),
			}}.direct(tc.step)
			s.Require().NoError(err)
			s.ErrorIs(l.fs.Chown(tc.path, os.Getuid(), os.Getgid()), tc.want)
		})
	}
}

func (s *StepsTestSuite) TestServedInstall() {
	// escalations is how many steps the agent asked the broker for.
	var escalations int
	errBoom := errors.New("boom")
	in := UpdateInput{
		Components: []Part{Agent}, Binary: "/usr/local/bin/osapi", Object: "osapi-1.1.0",
		SHA256: "282721ce79a6517f6c85b31c7b3bbdbaab1122e21c2fb82f562333838d6756c9",
	}
	managed := UpdateInput{
		Components: []Part{Agent}, Binary: "/usr/local/bin/osapi", Managed: true,
	}
	// unsigned is in, for a development build.
	unsigned := in
	unsigned.AllowUnsigned = true
	now := time.Date(2026, 12, 20, 9, 4, 44, 0, time.UTC)
	// key is build key 2 of the fleet, which signed the object of in.
	key, err := buildkey.Load(context.Background(), memfs.New(), "/keys")
	s.Require().NoError(err)
	keys := []types.BuildKey{{Number: 2, PublicKey: key.PublicKey()}}
	sig, err := buildkey.Sign(context.Background(), types.BuildSignature{
		Key: 2, SHA256: in.SHA256, SignedBy: "alice", SignedAt: now,
		Extensions: []types.BuildModule{},
	}, key.Sign)
	s.Require().NoError(err)
	// fleet is the store of the fleet, with the signature of the object, the
	// keys, and an error of each read.
	fleet := func(got types.BuildSignature, sigErr error, list []types.BuildKey, keysErr error) func(*gomock.Controller) behavior.Builds {
		return func(ctrl *gomock.Controller) behavior.Builds {
			b := mocks.NewMockBuilds(ctrl)
			b.EXPECT().BuildSignature(gomock.Any(), in.SHA256).Return(got, sigErr)
			if sigErr == nil {
				b.EXPECT().BuildKeys(gomock.Any()).Return(list, keysErr)
			}

			return b
		}
	}
	// object is an object store with the binary of in.
	object := func(ctrl *gomock.Controller) behavior.Objects {
		o := mocks.NewMockObjects(ctrl)
		o.EXPECT().Object(gomock.Any(), "osapi-1.1.0").
			Return([]byte("osapi 1.1.0"), types.ContentRaw, nil)

		return o
	}
	// ranAt is a host that ran a job of the Cluster spec made at text.
	ranAt := func(text string) func() avfs.VFS {
		return func() avfs.VFS {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll(AgentDir, 0o755))
			s.Require().NoError(fs.WriteFile(SpecJob, []byte(text), 0o600))

			return fs
		}
	}
	// newest is the time at SpecJob of fs.
	newest := func(fs avfs.VFS) string {
		data, err := fs.ReadFile(SpecJob)
		s.Require().NoError(err)

		return string(data)
	}
	tests := []struct {
		name string
		// created is when the controller made the job; zero is no job.
		created time.Time
		// objects is the object store of the host; nil is none.
		objects func(*gomock.Controller) behavior.Objects
		// builds are the build keys and the signatures of the fleet; nil is
		// none.
		builds func(*gomock.Controller) behavior.Builds
		// buildErr is the error of a read of the build information of the
		// object; nil is a build with no module.
		buildErr error
		fs       func() avfs.VFS
		in       UpdateInput
		// stepErr is what the broker gives back for a step that failed.
		stepErr error
		// replaced is a broker of the old build that puts the binary in place
		// and stops there, at the first step.
		replaced bool
		// platform is the platform of the host, for a chain in this process.
		platform     behavior.PlatformName
		validateFunc func(got *UpdateStepInput, fs avfs.VFS, err error)
	}{
		{
			name: "when the broker of the old build puts the binary in place, the agent asks the " +
				"broker of the new build for the step again, with no binary",
			objects:  object,
			builds:   fleet(sig, nil, keys, nil),
			in:       in,
			replaced: true,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.Require().NoError(err)
				s.Equal(2, escalations)
				s.Empty(got.SHA256)
				s.True(got.Later)
			},
		},
		{
			name: "when osapi install has the files of NATS, the chain runs in this process, and " +
				"no step gets them",
			platform: behavior.PlatformLinux,
			in: UpdateInput{
				Components: []Part{Controller}, Binary: "/usr/local/bin/osapi",
				NATSURL: "tls://192.0.2.10:4222", NATSAuth: `{"controller.creds":"c"}`,
			},
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.ErrorContains(err, "read the binary")
				s.Nil(got)
			},
		},
		{
			name: "when osapi install names the credentials of the units, the chain runs in this " +
				"process, and no step gets them",
			platform: behavior.PlatformLinux,
			in: UpdateInput{
				Components: []Part{NATS}, Binary: "/usr/local/bin/osapi",
				Credentials: []string{ServerNATS},
			},
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.ErrorContains(err, "read the binary")
				s.Nil(got)
			},
		},
		{
			name:     "when the binary is a link, the chain in this process refuses it",
			platform: behavior.PlatformLinux,
			fs:       s.linkedBinary,
			in: UpdateInput{
				Components: []Part{Controller}, Binary: "/usr/local/bin/osapi",
				NATSURL: "tls://192.0.2.10:4222", NATSAuth: `{"controller.creds":"c"}`,
			},
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.ErrorIs(err, privileged.ErrLink)
				s.Nil(got)
			},
		},
		{
			name:     "when the chain does not build for the URL of NATS, it is the error",
			platform: "darwin",
			in: UpdateInput{
				Components: []Part{NATS}, Binary: "/usr/local/bin/osapi",
				NATSURL: "tls://192.0.2.10:4222",
			},
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
				s.Nil(got)
			},
		},
		{
			name: "when the request names an object that a key of the fleet signed, the step gets " +
				"its SHA-256 and the agent removes it after the step",
			objects: object,
			builds:  fleet(sig, nil, keys, nil),
			in:      in,
			validateFunc: func(got *UpdateStepInput, fs avfs.VFS, err error) {
				s.Require().NoError(err)
				s.Equal(in.SHA256, got.SHA256)
				s.True(got.Later)
				var given types.BuildSignature
				s.Require().NoError(json.Unmarshal([]byte(got.Signature), &given))
				s.Equal(sig.Signature, given.Signature)
				_, err = fs.Stat(Staged)
				s.ErrorIs(err, avfs.ErrNoSuchFileOrDir)
			},
		},
		{
			name: "when the host has the binary already, the agent gets no object",
			objects: func(ctrl *gomock.Controller) behavior.Objects {
				return mocks.NewMockObjects(ctrl)
			},
			fs: func() avfs.VFS {
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll("/usr/local/bin", 0o755))
				s.Require().NoError(avfs.WriteFile(fs, in.Binary, []byte("osapi 1.1.0"), 0o755))

				return fs
			},
			in: in,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.Require().NoError(err)
				s.Empty(got.SHA256)
			},
		},
		{
			name: "when the host has another binary, the step gets the SHA-256 of the object",
			objects: func(ctrl *gomock.Controller) behavior.Objects {
				o := mocks.NewMockObjects(ctrl)
				o.EXPECT().Object(gomock.Any(), "osapi-1.1.0").
					Return([]byte("osapi 1.1.0"), types.ContentRaw, nil)

				return o
			},
			fs: func() avfs.VFS {
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll("/usr/local/bin", 0o755))
				s.Require().NoError(avfs.WriteFile(fs, in.Binary, []byte("osapi 1.0.0"), 0o755))

				return fs
			},
			in: unsigned,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.Require().NoError(err)
				s.Equal(in.SHA256, got.SHA256)
			},
		},
		{
			name: "when the binary of the host cannot be read, the step gets the SHA-256 of the object",
			objects: func(ctrl *gomock.Controller) behavior.Objects {
				o := mocks.NewMockObjects(ctrl)
				o.EXPECT().Object(gomock.Any(), "osapi-1.1.0").
					Return([]byte("osapi 1.1.0"), types.ContentRaw, nil)

				return o
			},
			fs: func() avfs.VFS {
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll(in.Binary, 0o755))

				return fs
			},
			in: unsigned,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.Require().NoError(err)
				s.Equal(in.SHA256, got.SHA256)
			},
		},
		{
			name: "when the host has no object store, it is the error",
			in:   in,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.EqualError(err, "the object osapi-1.1.0: this host has no object store")
				s.Nil(got)
			},
		},
		{
			name: "when the object cannot be read, it is the error",
			objects: func(ctrl *gomock.Controller) behavior.Objects {
				o := mocks.NewMockObjects(ctrl)
				o.EXPECT().Object(gomock.Any(), gomock.Any()).Return(nil, types.ContentRaw, errBoom)

				return o
			},
			in: in,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.ErrorIs(err, errBoom)
				s.Nil(got)
			},
		},
		{
			name:    "when the request allows a development build, the agent reads no signature",
			objects: object,
			in:      unsigned,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.Require().NoError(err)
				s.Equal(in.SHA256, got.SHA256)
				s.Empty(got.Signature)
			},
		},
		{
			name:    "when the host has no store of the signatures, it puts no binary on the host",
			objects: object,
			in:      in,
			validateFunc: func(got *UpdateStepInput, fs avfs.VFS, err error) {
				s.ErrorIs(err, ErrUnsigned)
				s.ErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(err, "this host has no store of the signatures of the fleet")
				s.Nil(got)
				_, err = fs.Stat(Staged)
				s.ErrorIs(err, avfs.ErrNoSuchFileOrDir)
			},
		},
		{
			name:    "when the fleet has no signature of the object, it puts no binary on the host",
			objects: object,
			builds:  fleet(types.BuildSignature{}, errBoom, nil, nil),
			in:      in,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.ErrorIs(err, ErrUnsigned)
				s.ErrorIs(err, errBoom)
				s.Nil(got)
			},
		},
		{
			name:     "when the build information of the object does not read, it puts no binary on the host",
			objects:  object,
			builds:   fleet(sig, nil, keys, nil),
			buildErr: errBoom,
			in:       in,
			validateFunc: func(got *UpdateStepInput, fs avfs.VFS, err error) {
				s.ErrorIs(err, ErrUnsigned)
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "read the build information")
				s.Nil(got)
				_, err = fs.Stat(Staged)
				s.ErrorIs(err, avfs.ErrNoSuchFileOrDir)
			},
		},
		{
			name:    "when the keys of the fleet do not read, it puts no binary on the host",
			objects: object,
			builds:  fleet(sig, nil, nil, errBoom),
			in:      in,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.ErrorIs(err, ErrUnsigned)
				s.ErrorIs(err, errBoom)
				s.Nil(got)
			},
		},
		{
			name:    "when the key that signed the object is revoked, it puts no binary on the host",
			objects: object,
			builds: fleet(sig, nil, []types.BuildKey{
				{Number: 2, PublicKey: key.PublicKey(), RevokedAt: now},
			}, nil),
			in: in,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.ErrorIs(err, ErrUnsigned)
				s.ErrorContains(err, "build key 2, which signed the build, is revoked")
				s.Nil(got)
			},
		},
		{
			name: "when the state directory of the agent cannot be made, it is the error",
			objects: func(ctrl *gomock.Controller) behavior.Objects {
				o := mocks.NewMockObjects(ctrl)
				o.EXPECT().
					Object(gomock.Any(), gomock.Any()).
					Return([]byte("x"), types.ContentRaw, nil)

				return o
			},
			fs: func() avfs.VFS {
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll("/var/lib", 0o755))
				s.Require().NoError(fs.WriteFile(StateDir, nil, 0o600))

				return fs
			},
			in: unsigned,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.Error(err)
				s.Nil(got)
			},
		},
		{
			name: "when the step refuses a key of the spec, the install is an invalid input",
			in: UpdateInput{
				Components: []Part{Agent}, Binary: "/usr/local/bin/osapi", Managed: true,
				AgentKeys: map[string]any{"agent.max_jobs": 0},
			},
			// What Escalate gives for a step that exits 3, as privileged
			// tests: the error of the step, of the kind invalid.
			stepErr: fmt.Errorf("install install: %w", behavior.ErrInvalid),
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.ErrorIs(err, behavior.ErrInvalid)
				s.Equal([]string{"agent.max_jobs=0"}, got.AgentKeys)
			},
		},
		{
			name: "when the request names no object, the step gets no SHA-256",
			in:   UpdateInput{Components: []Part{Agent}, Binary: "/usr/local/bin/osapi"},
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.Require().NoError(err)
				s.Empty(got.SHA256)
			},
		},
		{
			name:    "when the job of the spec is the first one, it runs and the host keeps its time",
			created: now.Add(-time.Minute),
			in:      managed,
			validateFunc: func(got *UpdateStepInput, fs avfs.VFS, err error) {
				s.Require().NoError(err)
				s.NotNil(got)
				s.Equal("2026-12-20T09:03:44Z", newest(fs))
			},
		},
		{
			name:    "when a newer job of the spec ran, the older one changes nothing",
			created: now.Add(-7 * time.Minute),
			fs:      ranAt("2026-12-20T09:04:28Z"),
			in:      managed,
			validateFunc: func(got *UpdateStepInput, fs avfs.VFS, err error) {
				s.ErrorIs(err, ErrOlderJob)
				s.Nil(got)
				s.Equal("2026-12-20T09:04:28Z", newest(fs))
			},
		},
		{
			name:    "when the same job comes again, it runs",
			created: now.Add(-time.Minute),
			fs:      ranAt("2026-12-20T09:03:44Z"),
			in:      managed,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.Require().NoError(err)
				s.NotNil(got)
			},
		},
		{
			name:    "when the time of the newest job is not past, the job runs and replaces it",
			created: now.Add(-time.Minute),
			fs:      ranAt("2027-12-20T09:03:44Z"),
			in:      managed,
			validateFunc: func(got *UpdateStepInput, fs avfs.VFS, err error) {
				s.Require().NoError(err)
				s.NotNil(got)
				s.Equal("2026-12-20T09:03:44Z", newest(fs))
			},
		},
		{
			name:    "when an older job is not of the spec, it runs",
			created: now.Add(-7 * time.Minute),
			fs:      ranAt("2026-12-20T09:04:28Z"),
			in:      UpdateInput{Components: []Part{Agent}, Binary: "/usr/local/bin/osapi"},
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.Require().NoError(err)
				s.NotNil(got)
			},
		},
		{
			name:    "when the time of the newest job cannot be read, it is the error",
			created: now,
			fs: func() avfs.VFS {
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll(SpecJob, 0o755))

				return fs
			},
			in: managed,
			validateFunc: func(got *UpdateStepInput, _ avfs.VFS, err error) {
				s.ErrorContains(err, "read "+SpecJob)
				s.Nil(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			fs := avfs.VFS(memfs.New())
			if tc.fs != nil {
				fs = tc.fs()
			}
			var got *UpdateStepInput
			escalations = 0
			esc := mocks.NewMockEscalator(ctrl)
			esc.EXPECT().Escalate(gomock.Any(), name, stepInstall, gomock.Any()).AnyTimes().
				DoAndReturn(func(_ context.Context, _, _ string, in any) ([]byte, error) {
					si := in.(UpdateStepInput)
					got = &si
					escalations++
					if tc.stepErr != nil {
						return nil, tc.stepErr
					}
					if tc.replaced && escalations == 1 {
						return []byte(`{"changed":true,"replaced":true,"steps":[]}`), nil
					}

					return []byte(`{"changed":true,"steps":[]}`), nil
				})
			h := behavior.Host{
				FS: fs, Escalator: esc, Root: mocks.NewMockRootRunner(ctrl),
				Now:      func() time.Time { return now },
				Platform: tc.platform, Logger: slog.Default(),
				FileState: localstate.New(fs, localstate.Dir),
				BuildInfo: func(io.ReaderAt) (*debug.BuildInfo, error) {
					return &debug.BuildInfo{}, tc.buildErr
				},
			}
			if tc.objects != nil {
				h.Objects = tc.objects(ctrl)
			}
			if tc.builds != nil {
				h.Builds = tc.builds(ctrl)
			}
			ctx := internalbehavior.WithJob(context.Background(), "job-1", "", tc.created)
			_, err := served{h: h}.Install(ctx, tc.in)
			tc.validateFunc(got, fs, err)
		})
	}
}

func (s *StepsTestSuite) TestServedPlan() {
	errBoom := errors.New("boom")
	tests := []struct {
		name     string
		platform behavior.PlatformName
		in       GetInput
		// compares and steps are how many steps compare and plan the
		// escalator gets, and compareErr the error of compare.
		compares     int
		steps        int
		compareErr   error
		fs           func() avfs.VFS
		validateFunc func(plan any, err error)
	}{
		{
			name: "when the request has no files of NATS, the step compare reads the trust, " +
				"and the step plan gets only its states",
			platform: behavior.PlatformLinux,
			in:       GetInput{Components: []Part{Agent}},
			compares: 1,
			steps:    1,
			validateFunc: func(plan any, err error) {
				s.NoError(err)
				s.Equal(PlanStepInput{
					Components: []string{"agent"}, Trust: []string{AgentKeyDir + "=same"},
				}, plan)
			},
		},
		{
			name:       "when the step compare fails, it is the error, and no plan runs",
			platform:   behavior.PlatformLinux,
			in:         GetInput{Components: []Part{Agent}},
			compares:   1,
			compareErr: errBoom,
			validateFunc: func(plan any, err error) {
				s.ErrorIs(err, errBoom)
				s.Nil(plan)
			},
		},
		{
			name:     "when osapi install has the files of NATS, it plans in this process",
			platform: behavior.PlatformLinux,
			in: GetInput{
				Components: []Part{Controller}, NATSAuth: `{"controller.creds":"c"}`,
			},
			validateFunc: func(_ any, err error) { s.ErrorContains(err, "read the binary") },
		},
		{
			name: "when osapi install names the credentials of the units, it plans in this " +
				"process, and no step gets them",
			platform: behavior.PlatformLinux,
			in:       GetInput{Components: []Part{NATS}, Credentials: []string{ServerNATS}},
			validateFunc: func(_ any, err error) {
				s.ErrorContains(err, "read the binary")
			},
		},
		{
			name:     "when the binary is a link, the plan in this process refuses it",
			platform: behavior.PlatformLinux,
			fs:       s.linkedBinary,
			in: GetInput{
				Components: []Part{Controller}, NATSAuth: `{"controller.creds":"c"}`,
			},
			validateFunc: func(_ any, err error) { s.ErrorIs(err, privileged.ErrLink) },
		},
		{
			name:     "when the chain does not build, it is the error",
			platform: "darwin",
			in: GetInput{
				Components: []Part{Controller}, NATSAuth: `{"controller.creds":"c"}`,
			},
			validateFunc: func(_ any, err error) { s.ErrorIs(err, behavior.ErrUnsupported) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			executable = func() (string, error) { return "/usr/local/bin/osapi", nil }
			esc := mocks.NewMockEscalator(gomock.NewController(s.T()))
			esc.EXPECT().Escalate(gomock.Any(), name, stepCompare,
				CompareStepInput{Components: names(tc.in.Components)}).Times(tc.compares).
				Return([]byte(`{"files":[{"path":"`+AgentKeyDir+`","state":"same"}]}`),
					tc.compareErr)
			var plan any
			esc.EXPECT().Escalate(gomock.Any(), name, stepPlan, gomock.Any()).Times(tc.steps).
				DoAndReturn(func(_ context.Context, _, _ string, in any) ([]byte, error) {
					plan = in

					return []byte(`{"changed":true,"steps":[]}`), nil
				})
			fs := avfs.VFS(memfs.New())
			if tc.fs != nil {
				fs = tc.fs()
			}
			_, err := served{h: behavior.Host{
				FS: fs, Escalator: esc, Platform: tc.platform, Logger: slog.Default(),
				FileState: localstate.New(fs, localstate.Dir),
			}}.Plan(context.Background(), tc.in)
			tc.validateFunc(plan, err)
		})
	}
}

func (s *StepsTestSuite) TestServedUninstall() {
	now := time.Date(2026, 12, 20, 9, 10, 0, 0, time.UTC)
	tests := []struct {
		name string
		// created is when the controller made the job; zero is no job.
		created time.Time
		// newest is the time at SpecJob; "" is a host with no file.
		newest string
		// broker is whether the host has a root broker, as one whose agent
		// runs the uninstall has.
		broker bool
		want   UninstallStepInput
		// wantErr is the error of a job that runs no step; nil is a step.
		wantErr error
	}{
		{
			name:   "when the agent runs the uninstall, the step removes the agent later",
			broker: true,
			want:   UninstallStepInput{Components: []string{"agent"}, Purge: true, Later: true},
		},
		{
			name: "when osapi uninstall runs on the host, the step removes the agent at once",
			want: UninstallStepInput{Components: []string{"agent"}, Purge: true},
		},
		{
			name:    "when the job is newer than the last install of the spec, it runs",
			created: now.Add(-time.Minute),
			newest:  "2026-12-20T09:04:28Z",
			broker:  true,
			want:    UninstallStepInput{Components: []string{"agent"}, Purge: true, Later: true},
		},
		{
			name:    "when a newer install of the spec ran, the older job changes nothing",
			created: time.Date(2026, 12, 20, 8, 57, 42, 0, time.UTC),
			newest:  "2026-12-20T09:04:28Z",
			broker:  true,
			wantErr: ErrOlderJob,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			esc := mocks.NewMockEscalator(ctrl)
			if tc.wantErr == nil {
				esc.EXPECT().Escalate(gomock.Any(), name, stepUninstall, tc.want).
					Return([]byte(`{"changed":true,"steps":[]}`), nil)
			}
			fs := memfs.New()
			if tc.newest != "" {
				s.Require().NoError(fs.MkdirAll(AgentDir, 0o755))
				s.Require().NoError(fs.WriteFile(SpecJob, []byte(tc.newest), 0o600))
			}
			h := behavior.Host{FS: fs, Escalator: esc, Now: func() time.Time { return now }}
			if tc.broker {
				h.Root = mocks.NewMockRootRunner(ctrl)
			}
			_, err := served{h: h}.Uninstall(
				internalbehavior.WithJob(context.Background(), "job-1", "", tc.created),
				DeleteInput{Components: []Part{Agent}, Purge: true},
			)
			s.ErrorIs(err, tc.wantErr)
		})
	}
}
