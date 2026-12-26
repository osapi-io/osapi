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
package agentprivileged_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/cli/commands/agentprivileged"
	"github.com/osapi-io/osapi/internal/privileged"
)

type MethodsPublicTestSuite struct {
	suite.Suite
	fs     avfs.VFS
	groups [][]string
	// records are the journal entries that the commands wrote, spans the
	// spans that their tracer exported, and log what they logged.
	records []privileged.Entry
	audits  []audit.Entry
	spans   *tracetest.SpanRecorder
	log     *bytes.Buffer
	// provider is the tracer provider before the test, which the tracer
	// of the commands replaces.
	provider trace.TracerProvider
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

func (s *MethodsPublicTestSuite) SetupSuite() {
	behavior.Reset()
	files := behavior.Register(behavior.Define("files", "Files", behavior.Node,
		behavior.Internal, behavior.Groups("adm")))
	behavior.Register(behavior.Define("sysctl", "Kernel parameters", behavior.Node,
		behavior.Requires(files)))
	behavior.Register(behavior.Define("hostname", "Hostname", behavior.Node))
}

func (s *MethodsPublicTestSuite) TearDownSuite() {
	behavior.Reset()
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.fs = memfs.New()
	s.groups = nil
	s.records = nil
	s.audits = nil
	s.spans = tracetest.NewSpanRecorder()
	s.log = &bytes.Buffer{}
	s.provider = otel.GetTracerProvider()
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.provider)
}

// commandSpans are the root spans of the commands that the tracer
// exported: not the spans of their writes, such as file.write.
func (s *MethodsPublicTestSuite) commandSpans() []sdktrace.ReadOnlySpan {
	var out []sdktrace.ReadOnlySpan
	for _, sp := range s.spans.Ended() {
		if !sp.Parent().IsValid() {
			out = append(out, sp)
		}
	}

	return out
}

// span is the one root span that the tracer exported, by name.
func (s *MethodsPublicTestSuite) span(
	name string,
) sdktrace.ReadOnlySpan {
	ended := s.commandSpans()
	s.Require().Len(ended, 1)
	s.Equal(name, ended[0].Name())

	return ended[0]
}

const enabled = "/etc/osapi/privileged/enabled"

// hostname is the items of an enabled list that names only hostname.
var hostname = []agentprivileged.Item{{Name: "hostname", Enabled: true, Granted: true}}

// deps are root's, with groups that change when changed.
func (s *MethodsPublicTestSuite) deps(
	changed bool,
	err error,
) agentprivileged.Deps {
	return agentprivileged.Deps{
		FS:      s.fs,
		GOOS:    "linux",
		EUID:    func() int { return 0 },
		Enabled: enabled,
		Groups: func(_ context.Context, groups []string) (bool, error) {
			s.groups = append(s.groups, groups)

			return changed, err
		},
		SudoUser: func() string { return "alice" },
		Record:   func(e privileged.Entry) { s.records = append(s.records, e) },
		Audit:    s.writer().Write,
		Tracer: func(context.Context, string) (func(context.Context) error, error) {
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))

			return func(context.Context) error { return nil }, nil
		},
		Logger: slog.New(slog.NewTextHandler(s.log, nil)),
	}
}

// writer is a mock audit Writer that keeps each entry of enable and
// disable in s.audits.
func (s *MethodsPublicTestSuite) writer() *auditmocks.MockWriter {
	keep := func(_ context.Context, e audit.Entry) error {
		s.audits = append(s.audits, e)

		return nil
	}
	w := auditmocks.NewMockWriter(gomock.NewController(s.T()))
	w.EXPECT().Write(gomock.Any(), audittest.Action("agent.privileged.enable")).
		DoAndReturn(keep).AnyTimes()
	w.EXPECT().Write(gomock.Any(), audittest.Action("agent.privileged.disable")).
		DoAndReturn(keep).AnyTimes()

	return w
}

// noRename is a file system that stops a write before its rename, as a
// process that stops part way.
type noRename struct {
	avfs.VFS
}

// noMkdir is a file system that cannot make a directory.
type noMkdir struct {
	avfs.VFS
}

func (noMkdir) MkdirAll(string, fs.FileMode) error { return errors.New("read-only") }

func (noRename) Rename(string, string) error { return errors.New("stopped") }

// row is a row of the tests of Enable, Disable and List.
type row struct {
	name     string
	changed  bool
	applyErr error
	names    []string
	// setup changes the dependencies of the row.
	setup        func(d *agentprivileged.Deps)
	validateFunc func(got agentprivileged.ListOutput, err error)
}

func (s *MethodsPublicTestSuite) TestEnable() {
	tests := []row{
		{
			name:    "when behaviors are added, each behavior that they use is granted",
			changed: true,
			names:   []string{"sysctl", "hostname", "sysctl"},
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]agentprivileged.Item{
					{Name: "files", Granted: true},
					{Name: "hostname", Enabled: true, Granted: true},
					{Name: "sysctl", Enabled: true, Granted: true},
				}, got.Items)
				s.Contains(got.Next, "the agent restarted")
				s.Equal([][]string{{"adm"}}, s.groups)
				data, err := avfs.ReadFile(s.fs, enabled)
				s.Require().NoError(err)
				s.Contains(string(data), "\nhostname\nsysctl\n")
				span := s.span("agent.privileged.enable")
				s.Equal(codes.Unset, span.Status().Code)
				s.Equal([]attribute.KeyValue{
					attribute.StringSlice(
						"osapi.privileged.behaviors",
						[]string{"hostname", "sysctl"},
					),
				}, span.Attributes())
				s.Equal([]privileged.Entry{{
					Behavior: "hostname,sysctl", What: "enable", Result: "ok",
					RequestedBy: "alice", TraceID: span.SpanContext().TraceID().String(),
				}}, s.records)
				s.Require().Len(s.audits, 1)
				s.Equal("agent.privileged.enable", s.audits[0].Action)
				s.Equal("hostname,sysctl", s.audits[0].Target)
				s.Equal("ok", s.audits[0].RequestSummary)
			},
		},
		{
			name:  "when the behaviors are enabled already, the list does not change",
			names: []string{"hostname"},
			setup: func(d *agentprivileged.Deps) {
				_, err := agentprivileged.Enable(context.Background(), *d,
					agentprivileged.NamesInput{Names: []string{"hostname"}})
				s.Require().NoError(err)
				s.records = nil
			},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Empty(s.records)
			},
		},
		{
			name:  "when the tracer does not start, the change goes on and sends no span",
			names: []string{"hostname"},
			setup: func(d *agentprivileged.Deps) {
				d.Tracer = func(context.Context, string) (func(context.Context) error, error) {
					return nil, errors.New("no exporter")
				}
			},
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal(hostname, got.Items)
				s.Empty(s.spans.Ended())
				s.Contains(s.log.String(), "the tracer did not start")
				s.Len(s.records, 1)
			},
		},
		{
			name:  "when the groups do not change, the agent does not restart",
			names: []string{"hostname"},
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Empty(got.Next)
				s.Equal([][]string{nil}, s.groups)
			},
		},
		{
			name:  "when osapi does not have the behavior",
			names: []string{"nope"},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.ErrorContains(err, "no behavior nope")
			},
		},
		{
			name:  "when the user is not root",
			names: []string{"x"},
			setup: func(d *agentprivileged.Deps) {
				d.EUID = func() int { return 501 }
			},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.ErrorIs(err, agentprivileged.ErrNotRoot)
			},
		},
		{
			name:  "when the list cannot be read",
			names: []string{"hostname"},
			setup: func(*agentprivileged.Deps) {
				s.Require().NoError(s.fs.MkdirAll(enabled, 0o755))
			},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.ErrorContains(err, "read "+enabled)
			},
		},
		{
			name:  "when the directory cannot be made",
			names: []string{"hostname"},
			setup: func(d *agentprivileged.Deps) {
				d.FS = noMkdir{s.fs}
			},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.ErrorContains(err, "make the directory of "+enabled+": read-only")
			},
		},
		{
			name:  "when the write stops part way, the list keeps what it had",
			names: []string{"sysctl"},
			setup: func(d *agentprivileged.Deps) {
				s.Require().NoError(s.fs.MkdirAll("/etc/osapi/privileged", 0o755))
				s.Require().
					NoError(avfs.WriteFile(s.fs, enabled, []byte("hostname\n"), 0o644))
				d.FS = noRename{s.fs}
			},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.ErrorContains(err, "write "+enabled+": ")
				data, readErr := avfs.ReadFile(s.fs, enabled)
				s.Require().NoError(readErr)
				s.Equal("hostname\n", string(data))
				s.Empty(s.audits)
				s.Len(s.records, 1)
			},
		},
		{
			name:     "when the groups cannot be applied",
			applyErr: errors.New("no unit"),
			names:    []string{"hostname"},
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.ErrorContains(err, "apply the groups to the agent's unit: no unit")
				s.Equal(hostname, got.Items)
				s.Equal(codes.Error, s.span("agent.privileged.enable").Status().Code)
				s.Require().Len(s.records, 1)
				s.Equal("error: apply the groups to the agent's unit: no unit",
					s.records[0].Result)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps(tc.changed, tc.applyErr)
			if tc.setup != nil {
				tc.setup(&d)
			}

			tc.validateFunc(
				agentprivileged.Enable(
					context.Background(),
					d,
					agentprivileged.NamesInput{Names: tc.names},
				),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestDisable() {
	tests := []row{
		{
			name:  "when behaviors are removed, one that is not enabled is not an error",
			names: []string{"sysctl", "nope"},
			setup: func(d *agentprivileged.Deps) {
				_, err := agentprivileged.Enable(context.Background(), *d,
					agentprivileged.NamesInput{Names: []string{"sysctl", "hostname"}})
				s.Require().NoError(err)
			},
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal(hostname, got.Items)
				s.Require().Len(s.records, 2)
				s.Equal("sysctl", s.records[1].Behavior)
				s.Equal("disable", s.records[1].What)
				s.Require().Len(s.audits, 2)
				s.Equal("agent.privileged.disable", s.audits[1].Action)
				s.Equal("sysctl", s.audits[1].Target)
				s.Equal("alice", s.records[1].RequestedBy)
				ended := s.commandSpans()
				s.Require().Len(ended, 2)
				s.Equal("agent.privileged.disable", ended[1].Name())
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps(tc.changed, tc.applyErr)
			if tc.setup != nil {
				tc.setup(&d)
			}

			tc.validateFunc(
				agentprivileged.Disable(
					context.Background(),
					d,
					agentprivileged.NamesInput{Names: tc.names},
				),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	tests := []row{
		{
			name: "when there is no list, nothing is enabled",
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]agentprivileged.Item{}, got.Items)
			},
		},
		{
			name: "when there is a list, it gives the list and what it grants",
			setup: func(*agentprivileged.Deps) {
				s.Require().NoError(s.fs.MkdirAll("/etc/osapi/privileged", 0o755))
				s.Require().NoError(avfs.WriteFile(s.fs, enabled, []byte("# x\nsysctl\n"), 0o644))
			},
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]agentprivileged.Item{
					{Name: "files", Granted: true},
					{Name: "sysctl", Enabled: true, Granted: true},
				}, got.Items)
			},
		},
		{
			name: "when the list names no behavior of the binary, the name is not granted",
			setup: func(*agentprivileged.Deps) {
				s.Require().NoError(s.fs.MkdirAll("/etc/osapi/privileged", 0o755))
				s.Require().NoError(avfs.WriteFile(s.fs, enabled, []byte("nope\n"), 0o644))
			},
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]agentprivileged.Item{{Name: "nope", Enabled: true}}, got.Items)
			},
		},
		{
			name: "when the list cannot be read",
			setup: func(*agentprivileged.Deps) {
				s.Require().NoError(s.fs.MkdirAll(enabled, 0o755))
			},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.ErrorContains(err, "read "+enabled)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps(tc.changed, tc.applyErr)
			if tc.setup != nil {
				tc.setup(&d)
			}

			tc.validateFunc(
				agentprivileged.List(context.Background(), d, agentprivileged.ListInput{}),
			)
		})
	}
}
