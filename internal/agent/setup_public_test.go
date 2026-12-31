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

package agent_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	agentMocks "github.com/osapi-io/osapi/internal/agent/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/provider/gohaitest"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type SetupPublicTestSuite struct {
	suite.Suite
}

func TestSetupPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SetupPublicTestSuite))
}

func (s *SetupPublicTestSuite) SetupSubTest() {
	agent.SetPlatformFns(func() string { return "rhel" }, func() bool { return false })
}

func (s *SetupPublicTestSuite) TearDownSubTest() {
	agent.ResetPlatformFns()
	agent.ResetNewGohaiFn()
	agent.ResetExtensionKeysErr()
}

// freePort returns a port that nothing listens on now.
func freePort(
	t *testing.T,
) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = l.Close() }()

	return l.Addr().(*net.TCPAddr).Port
}

// agentConfig starts an embedded server and returns an agent config that
// connects to it.
func agentConfig(
	t *testing.T,
) config.Config {
	var cfg config.Config
	cfg.NATS = config.NATS{
		Server: config.NATSServer{
			Host:      "127.0.0.1",
			Port:      freePort(t),
			StoreDir:  t.TempDir(),
			Namespace: "test",
			Auth:      config.NATSServerAuth{Type: "none"},
		},
		Stream: config.NATSStream{
			Name:     "JOBS",
			Subjects: "jobs.>",
			Storage:  "memory",
			Replicas: 1,
		},
		KV:        config.NATSKV{Bucket: "job-queue"},
		DLQ:       config.NATSDLQ{Storage: "memory", Replicas: 1},
		Registry:  config.NATSRegistry{Bucket: "agent-registry"},
		Facts:     config.NATSFacts{Bucket: "agent-facts"},
		State:     config.NATSState{Bucket: "agent-state"},
		Objects:   config.NATSObjects{Bucket: "file-objects"},
		FileState: config.NATSFileState{Bucket: "file-state"},
	}
	srv, err := server.New(context.Background(), slog.Default(), cfg.NATS, nil)
	require.NoError(t, err)
	t.Cleanup(func() { srv.Stop(context.Background()) })

	cfg.Agent.NATS = config.NATSConnection{
		URLs:       []string{fmt.Sprintf("nats://127.0.0.1:%d", cfg.NATS.Server.Port)},
		Namespace:  "test",
		ClientName: "test-agent",
		Auth:       config.NATSAuth{Type: "none"},
	}
	cfg.Agent.Hostname = "test-host"
	cfg.Controller.API.JobTimeout = "5s"

	return cfg
}

func (s *SetupPublicTestSuite) TestSetup() {
	tests := []struct {
		name    string
		cfg     func() config.Config
		setup   func()
		wantErr string
	}{
		{
			name: "when NATS runs makes the agent with its file operations",
			cfg:  func() config.Config { return agentConfig(s.T()) },
		},
		{
			name: "when the host is macOS, the agent does not start",
			cfg:  func() config.Config { return agentConfig(s.T()) },
			setup: func() {
				agent.SetPlatformFns(
					func() string { return "darwin" },
					func() bool { return false },
				)
			},
			wantErr: "the agent runs on Linux only",
		},
		{
			name: "when agent.facts.disabled names a gohai extension, the agent starts without it",
			cfg: func() config.Config {
				cfg := agentConfig(s.T())
				cfg.Agent.Facts.Disabled = []string{"test.raid"}
				return cfg
			},
		},
		{
			name: "when agent.facts.disabled names no collector of the facts, the agent does not start",
			cfg: func() config.Config {
				cfg := agentConfig(s.T())
				cfg.Agent.Facts.Disabled = []string{"acme.nope"}
				return cfg
			},
			wantErr: "agent.facts.disabled names acme.nope, which is not a collector of the facts of " +
				"the agent: kernel, hostname, cpu, init, package_mgr, network, virtualization, " +
				"cgroup, block_device, test.raid",
		},
		{
			name: "when gohai refuses the gohai extensions, the agent does not start",
			cfg:  func() config.Config { return agentConfig(s.T()) },
			setup: func() {
				agent.SetNewGohaiFn(func(...gohai.Option) (*gohai.Gohai, error) {
					return nil, errors.New(`gohai.Register got two extensions named "test.raid"`)
				})
			},
			wantErr: `the fact collectors of the agent: gohai.Register got two extensions named "test.raid"`,
		},
		{
			name: "when a gohai extension has the name of a built-in fact key, the agent does not start",
			cfg:  func() config.Config { return agentConfig(s.T()) },
			setup: func() {
				agent.SetExtensionKeysErr(errors.New(
					"the gohai extension interface.primary has the name of a built-in fact key"))
			},
			wantErr: "the fact keys of the agent: the gohai extension interface.primary has the name",
		},
		{
			name: "when the config names no file buckets makes the agent without them",
			cfg: func() config.Config {
				cfg := agentConfig(s.T())
				cfg.NATS.Objects.Bucket = ""
				cfg.NATS.FileState.Bucket = ""
				return cfg
			},
		},
		{
			name: "when a duration of the config does not parse, the agent does not start",
			cfg: func() config.Config {
				cfg := agentConfig(s.T())
				cfg.Agent.Exec.Timeout = "soon"
				return cfg
			},
			wantErr: "agent.exec.timeout: time: invalid duration",
		},
		{
			name: "when the join over NATS fails returns the error",
			cfg: func() config.Config {
				cfg := agentConfig(s.T())
				cfg.Agent.Join = "nats://hub?token=t"
				return cfg
			},
			wantErr: "join over NATS: ",
		},
		{
			name: "when nothing listens returns the error",
			cfg: func() config.Config {
				var cfg config.Config
				cfg.Agent.NATS = config.NATSConnection{
					URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", freePort(s.T()))},
					Auth: config.NATSAuth{Type: "none"},
				}
				return cfg
			},
			wantErr: "connect to NATS: ",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.setup != nil {
				tc.setup()
			}

			a, conn, err := agent.Setup(
				context.Background(),
				slog.Default(),
				memfs.New(),
				tc.cfg(),
				nil,
			)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				s.Nil(a)
				return
			}
			s.Require().NoError(err)
			defer bus.Close(conn.NATS)
			s.NotNil(a)
			s.Contains(a.SubComponents(), "agent.heartbeat")
		})
	}
}

func (s *SetupPublicTestSuite) TestNewBehaviorHost() {
	tests := []struct {
		name         string
		validateFunc func(h host.Host)
	}{
		{
			name: "the host reads the machine ID that the agent reads when it starts",
			validateFunc: func(h host.Host) {
				s.Equal("7c2e9a4f1b6d3e8a0c5f2b9d4e7a1c3f", h.ID())
			},
		},
		{
			name: "the host reads the hostname of the agent now",
			validateFunc: func(h host.Host) {
				s.Equal("web-02", h.Name())
			},
		},
		{
			name: "the host runs a caller's command when the enabled list names command, read at each call",
			validateFunc: func(h host.Host) {
				defer agent.ResetPreflight()
				agent.SetPreflightHost(nil, func() ([]string, error) {
					return []string{"sysctl", "command"}, nil
				})
				s.True(h.RunsCommands())
				agent.SetPreflightHost(nil, func() ([]string, error) {
					return []string{"sysctl"}, nil
				})
				s.False(h.RunsCommands())
				agent.SetPreflightHost(nil, func() ([]string, error) {
					return nil, errors.New("only root may own and write the enabled list")
				})
				s.False(h.RunsCommands())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			a := newTestAgent(newTestAgentParams{})
			h := agent.ExportNewBehaviorHost(a)
			// The agent reads its identity after the host is made.
			agent.SetAgentMachineID(a, "7c2e9a4f1b6d3e8a0c5f2b9d4e7a1c3f")
			agent.SetAgentHostname(a, "web-02")

			tc.validateFunc(h)
		})
	}
}

func (s *SetupPublicTestSuite) TestInContainer() {
	tests := []struct {
		name  string
		files map[string]string
		want  bool
	}{
		{
			name:  "docker, from /.dockerenv",
			files: map[string]string{"/.dockerenv": "", "/proc/cpuinfo": "processor\t: 0\n"},
			want:  true,
		},
		{
			name: "podman, which has no /.dockerenv",
			files: map[string]string{
				"/proc/1/environ": "PATH=/usr/bin\x00container=podman\x00",
				"/proc/cpuinfo":   "processor\t: 0\n",
			},
			want: true,
		},
		{
			name: "lxc",
			files: map[string]string{
				"/proc/1/environ": "container=lxc\x00",
				"/proc/cpuinfo":   "processor\t: 0\n",
			},
			want: true,
		},
		{
			name:  "a host that is not a container",
			files: map[string]string{"/proc/cpuinfo": "processor\t: 0\n"},
			want:  false,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs := memfs.New()
			for path, content := range tt.files {
				s.Require().NoError(fs.MkdirAll(filepath.Dir(path), 0o755))
				s.Require().NoError(fs.WriteFile(path, []byte(content), 0o644))
			}
			got := agent.ExportInContainer(context.Background(), source.Sources{
				FS: fs, Exec: gohaitest.Commands(s.T(), nil), Family: "debian",
			})
			s.Equal(tt.want, got)
		})
	}
}

func (s *SetupPublicTestSuite) TestDefaultContainerFn() {
	tests := []struct {
		name string
	}{
		{name: "when it reads the real host it agrees with inContainer"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			want := agent.ExportInContainer(context.Background(), source.Sources{})
			s.Equal(want, agent.ExportDefaultContainerFn(context.Background()))
		})
	}
}

func (s *SetupPublicTestSuite) TestGohaiFacts() {
	tests := []struct {
		name         string
		collector    string
		validateFunc func(err error)
	}{
		{
			name:      "when a collector does not exist, it fails",
			collector: "no-such-collector",
			validateFunc: func(err error) {
				s.Error(err)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, err := agent.ExportGohaiFacts(
				context.Background(),
				gohai.WithCollectors(tt.collector),
			)
			tt.validateFunc(err)
		})
	}
}

func (s *SetupPublicTestSuite) TestSubComponents() {
	tests := []struct {
		name         string
		metrics      config.MetricsServer
		validateFunc func(subs map[string]job.SubComponentInfo)
	}{
		{
			name: "when PKI and metrics are on, it reports them as ok",
			metrics: config.MetricsServer{
				Enabled: true,
				Host:    "127.0.0.1",
				Port:    9091,
				URL:     "http://vm.example:9091/metrics",
			},
			validateFunc: func(subs map[string]job.SubComponentInfo) {
				s.Equal("ok", subs["agent.pki"].Status)
				s.Equal("ok", subs["agent.metrics"].Status)
				s.Equal("http://127.0.0.1:9091", subs["agent.metrics"].Address)
				s.Equal("http://vm.example:9091/metrics", subs["agent.metrics"].URL)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			cfg := agentConfig(s.T())
			cfg.Agent.Metrics = tt.metrics

			a, conn, err := agent.Setup(context.Background(), slog.Default(), memfs.New(), cfg, nil)
			s.Require().NoError(err)
			s.T().Cleanup(func() { bus.Close(conn.NATS) })
			tt.validateFunc(a.SubComponents())
		})
	}
}

func (s *SetupPublicTestSuite) TestFileStores() {
	errDown := errors.New("nats: no responders available for request")
	tests := []struct {
		name       string
		cfg        config.NATS
		wantBucket string
		// wantErr is the error of a read of an object; nil is no store.
		wantErr error
	}{
		{
			name: "when NATS does not answer at the start, the agent keeps its file operations",
			cfg: config.NATS{
				Objects:   config.NATSObjects{Bucket: "file-objects"},
				FileState: config.NATSFileState{Bucket: "file-state"},
			},
			wantBucket: "test-file-state",
			wantErr:    errDown,
		},
		{
			name: "when the config names no Object Store, there are none",
			cfg:  config.NATS{FileState: config.NATSFileState{Bucket: "file-state"}},
		},
		{
			name: "when the config names no file-state bucket, there are none",
			cfg:  config.NATS{Objects: config.NATSObjects{Bucket: "file-objects"}},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			store := agentMocks.NewMockObjectReader(gomock.NewController(s.T()))
			bucket, objects := agent.ExportFileStores(store, "test", tc.cfg)

			s.Equal(tc.wantBucket, bucket)
			if tc.wantErr == nil {
				s.Nil(objects)

				return
			}
			store.EXPECT().ObjectGetBytes(gomock.Any(), "test-file-objects", "a").
				Return(nil, tc.wantErr)
			_, _, err := objects.Object(context.Background(), "a")
			s.ErrorIs(err, tc.wantErr)
		})
	}
}

func (s *SetupPublicTestSuite) TestOpen() {
	tests := []struct {
		name         string
		jsErr        error
		storeErr     error
		getErr       error
		info         *jetstream.ObjectInfo
		infoErr      error
		readErr      error
		validateFunc func(r io.ReadCloser, size int64, ct types.ContentType, err error, rec *tracetest.SpanRecorder)
	}{
		{
			name: "when the object is there streams it with its size and type",
			info: &jetstream.ObjectInfo{ObjectMeta: jetstream.ObjectMeta{
				Headers: nats.Header{"Osapi-Content-Type": []string{"template"}},
			}, Size: 3},
			validateFunc: func(r io.ReadCloser, size int64, ct types.ContentType, err error, rec *tracetest.SpanRecorder) {
				s.Require().NoError(err)
				s.Equal(int64(3), size)
				s.Equal(types.ContentTemplate, ct)
				s.Empty(rec.Ended())
				data, err := io.ReadAll(r)
				s.Require().NoError(err)
				s.Equal("abc", string(data))
				s.Require().NoError(r.Close())
				s.Require().Len(rec.Ended(), 1)
				s.Equal(codes.Unset, rec.Ended()[0].Status().Code)
			},
		},
		{
			name:    "when a read fails the span has the error at the close",
			info:    &jetstream.ObjectInfo{Size: 3},
			readErr: jetstream.ErrDigestMismatch,
			validateFunc: func(r io.ReadCloser, _ int64, _ types.ContentType, err error, rec *tracetest.SpanRecorder) {
				s.Require().NoError(err)
				_, err = io.ReadAll(r)
				s.ErrorIs(err, jetstream.ErrDigestMismatch)
				s.Require().NoError(r.Close())
				s.Require().Len(rec.Ended(), 1)
				s.Equal(codes.Error, rec.Ended()[0].Status().Code)
			},
		},
		{
			name:  "when the connection has no JetStream returns its error",
			jsErr: errors.New("not connected"),
			validateFunc: func(_ io.ReadCloser, _ int64, _ types.ContentType, err error, rec *tracetest.SpanRecorder) {
				s.EqualError(err, `object "a": not connected`)
				s.Require().Len(rec.Ended(), 1)
				s.Equal("objectstore.read", rec.Ended()[0].Name())
				s.Equal(codes.Error, rec.Ended()[0].Status().Code)
			},
		},
		{
			name:     "when the bucket does not open returns its error",
			storeErr: errors.New("no bucket"),
			validateFunc: func(_ io.ReadCloser, _ int64, _ types.ContentType, err error, _ *tracetest.SpanRecorder) {
				s.EqualError(err, `object "a": no bucket`)
			},
		},
		{
			name:   "when the store does not have the object is not found",
			getErr: jetstream.ErrObjectNotFound,
			validateFunc: func(_ io.ReadCloser, _ int64, _ types.ContentType, err error, _ *tracetest.SpanRecorder) {
				s.ErrorIs(err, behavior.ErrNotFound)
			},
		},
		{
			name:   "when the get fails returns its error",
			getErr: errors.New("store down"),
			validateFunc: func(_ io.ReadCloser, _ int64, _ types.ContentType, err error, _ *tracetest.SpanRecorder) {
				s.EqualError(err, `object "a": store down`)
			},
		},
		{
			name:    "when the info does not read closes the reader",
			infoErr: errors.New("boom"),
			validateFunc: func(_ io.ReadCloser, _ int64, _ types.ContentType, err error, rec *tracetest.SpanRecorder) {
				s.EqualError(err, `info of object "a": boom`)
				s.Require().Len(rec.Ended(), 1)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			rec := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
			defer otel.SetTracerProvider(previous)
			ctrl := gomock.NewController(s.T())
			reader := agentMocks.NewMockObjectReader(ctrl)
			js := agentMocks.NewMockJetStream(ctrl)
			store := agentMocks.NewMockObjectStore(ctrl)
			result := agentMocks.NewMockObjectResult(ctrl)
			reader.EXPECT().JetStream().Return(js, tc.jsErr)
			if tc.jsErr == nil {
				js.EXPECT().ObjectStore(gomock.Any(), "b").Return(store, tc.storeErr)
			}
			if tc.jsErr == nil && tc.storeErr == nil {
				store.EXPECT().Get(gomock.Any(), "a").Return(result, tc.getErr)
			}
			if tc.info != nil || tc.infoErr != nil {
				result.EXPECT().Info().Return(tc.info, tc.infoErr)
				result.EXPECT().Close().Return(nil)
			}
			if tc.info != nil {
				r := io.Reader(strings.NewReader("abc"))
				if tc.readErr != nil {
					r = iotest.ErrReader(tc.readErr)
				}
				result.EXPECT().Read(gomock.Any()).DoAndReturn(r.Read).AnyTimes()
			}

			r, size, ct, err := agent.ExportStoreObjects(reader, "b").
				Open(context.Background(), "a")

			tc.validateFunc(r, size, ct, err, rec)
		})
	}
}

func (s *SetupPublicTestSuite) TestObject() {
	tests := []struct {
		name      string
		get       error
		info      *jetstream.ObjectInfo
		infoErr   error
		wantType  types.ContentType
		wantErr   error
		wantError string
	}{
		{
			name: "when the upload gave a content type returns it",
			info: &jetstream.ObjectInfo{ObjectMeta: jetstream.ObjectMeta{
				Headers: nats.Header{"Osapi-Content-Type": []string{"template"}},
			}},
			wantType: types.ContentTemplate,
		},
		{
			name:     "when the object has no headers is raw",
			info:     &jetstream.ObjectInfo{},
			wantType: types.ContentRaw,
		},
		{
			name:      "when the info does not read returns its error",
			infoErr:   errors.New("boom"),
			wantError: "info of object \"a\": boom",
		},
		{
			name:    "when the store does not have the object is not found",
			get:     jetstream.ErrObjectNotFound,
			wantErr: behavior.ErrNotFound,
		},
		{
			name:      "when the store fails returns its error",
			get:       errors.New("store down"),
			wantError: "store down",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			store := agentMocks.NewMockObjectReader(gomock.NewController(s.T()))
			store.EXPECT().ObjectGetBytes(gomock.Any(), "b", "a").Return([]byte("x"), tc.get)
			if tc.get == nil {
				store.EXPECT().ObjectInfo(gomock.Any(), "b", "a").Return(tc.info, tc.infoErr)
			}

			content, contentType, err := agent.ExportStoreObjects(store, "b").
				Object(context.Background(), "a")

			switch {
			case tc.wantErr != nil:
				s.ErrorIs(err, tc.wantErr)
			case tc.wantError != "":
				s.ErrorContains(err, tc.wantError)
			default:
				s.Require().NoError(err)
				s.Equal("x", string(content))
				s.Equal(tc.wantType, contentType)
			}
		})
	}
}
