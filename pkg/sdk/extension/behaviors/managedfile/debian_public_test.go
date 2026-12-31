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

package managedfile_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/provider"
	"github.com/osapi-io/osapi/internal/provider/localstate"
	providermocks "github.com/osapi-io/osapi/internal/provider/mocks"
	"github.com/osapi-io/osapi/internal/rescue"
	rescuemocks "github.com/osapi-io/osapi/internal/rescue/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
)

const path = "/etc/osapi/example.conf"

// machineID is the machine ID of the host, which keys each record.
const machineID = "5f1c3e7a9b2d4f6e8a0c1e3f5a7b9d2c"

type DebianPublicTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	state *providermocks.MockFileState
	// spans records the spans of a row that sets the tracer provider.
	spans    *tracetest.SpanRecorder
	previous trace.TracerProvider
}

// stagedName is the name of the staged file of the rows that copy one.
const stagedName = "0123456789abcdef0123456789abcdef"

func (s *DebianPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.state = providermocks.NewMockFileState(s.ctrl)
	s.spans = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
}

func (s *DebianPublicTestSuite) TearDownSubTest() {
	managedfile.ResetMarshalJSON()
	managedfile.ResetFreeSpace()
	internalbehavior.Lookup(managedfile.Name).SetSettings(nil)
	otel.SetTracerProvider(s.previous)
}

// ended is the span name that the row ended.
func (s *DebianPublicTestSuite) ended(
	name string,
) sdktrace.ReadOnlySpan {
	for _, span := range s.spans.Ended() {
		if span.Name() == name {
			return span
		}
	}
	s.FailNow("no span " + name)

	return nil
}

func failMarshal(any) ([]byte, error) { return nil, errors.New("cannot encode") }

// machine is the machine ID of the host.
func machine() string { return machineID }

func (s *DebianPublicTestSuite) TestNewDebian() {
	hostname := "web-01"
	fs := memfs.New()
	s.Require().NoError(fs.MkdirAll("/etc/osapi", 0o755))
	store := localstate.New(fs, "/var/lib/osapi/state")
	tests := []struct {
		name         string
		h            behavior.Host
		wantErr      error
		validateFunc func(managedfile.Provider)
	}{
		{
			name:    "when the host has no file state store, it declines",
			h:       behavior.Host{Platform: "debian"},
			wantErr: behavior.ErrUnsupported,
		},
		{
			name: "when it has one, it builds",
			h: behavior.Host{
				Platform:  "debian",
				FS:        memfs.New(),
				FileState: providermocks.NewMockFileState(gomock.NewController(s.T())),
			},
		},
		{
			name: "when the host is renamed after a deploy, the file is still managed",
			h: behavior.Host{
				Platform:        "debian",
				FS:              fs,
				FileState:       store,
				FileStateBucket: "file-state",
				Hostname:        func() string { return hostname },
				MachineID:       machine,
			},
			validateFunc: func(p managedfile.Provider) {
				_, err := p.Write(context.Background(),
					managedfile.File{Path: path, Content: []byte("on\n")})
				s.Require().NoError(err)
				hostname = "web-03"
				got, err := managedfile.Status(context.Background(), p,
					managedfile.GetInput{Path: path})
				s.Require().NoError(err)
				s.Equal(managedfile.StateManaged, got.State)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			hostname = "web-01"
			p, err := behavior.Build(managedfile.Behavior, tc.h)
			// A rename after the build reaches the next job.
			hostname = "web-02"

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.NotNil(p)
			if tc.validateFunc != nil {
				tc.validateFunc(p.(managedfile.Provider))
			}
		})
	}
}

// TestWrite: a file that has the content changes only when osapi deployed
// it with other metadata, from another object or from the object as it was,
// or when a caller marked its record because its step after the write did
// not finish, or when the path has no record: the write of the record
// failed, or the agent stopped before it. A path with an unreadable record
// or an undeployed one stays as it is. A record keeps the object's checksum, which the stale
// check compares, and a secret's record keeps none.
func (s *DebianPublicTestSuite) TestWrite() {
	record := func(st managedfile.State) []byte {
		data, err := json.Marshal(st)
		s.Require().NoError(err)

		return data
	}
	// stored is s.state with one record, or none when err is not nil.
	stored := func(data []byte, err error) provider.FileState {
		var entry *jobmocks.MockKeyValueEntry
		if err == nil {
			entry = jobmocks.NewMockKeyValueEntry(s.ctrl)
			entry.EXPECT().Value().Return(data)
		}
		s.state.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).Return(entry, err)

		return s.state
	}
	// put expects one record write and checks it with check.
	put := func(check func(managedfile.State)) {
		s.state.EXPECT().KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
				var st managedfile.State
				s.Require().NoError(json.Unmarshal(data, &st))
				check(st)

				return 1, nil
			})
	}
	// flaky is a store on fs whose write number fail fails; 0 fails none.
	flaky := func(fs avfs.VFS, fail int) provider.FileState {
		local := localstate.New(fs, "/var/lib/osapi/state")
		puts := 0
		s.state.EXPECT().KVGet(gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(local.KVGet).AnyTimes()
		s.state.EXPECT().KVPut(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(ctx context.Context, b, k string, v []byte) (uint64, error) {
				puts++
				if puts == fail {
					return 0, errors.New("store down")
				}

				return local.KVPut(ctx, b, k, v)
			}).AnyTimes()

		return s.state
	}
	// saved is the record of path in st.
	saved := func(st provider.FileState) managedfile.State {
		e, err := st.KVGet(
			context.Background(),
			"file-state",
			managedfile.StateKey(machineID, path),
		)
		s.Require().NoError(err)
		var got managedfile.State
		s.Require().NoError(json.Unmarshal(e.Value(), &got))

		return got
	}
	object := managedfile.File{
		Path:         path,
		Content:      []byte("on\n"),
		Object:       "a.tmpl",
		ContentType:  "template",
		ObjectSHA256: "new",
	}
	secret := object
	secret.Secret = true
	meta := map[string]string{"setting": "on"}
	sameContent := managedfile.File{
		Path:     path,
		Content:  []byte("on\n"),
		Metadata: map[string]string{"a": "b"},
	}
	objectChanged := func(wantSHA string) func() {
		return func() {
			put(func(st managedfile.State) {
				s.Equal(wantSHA, st.ObjectSHA256)
				s.Equal("a.tmpl", st.ObjectName)
			})
		}
	}
	tests := []struct {
		name         string
		file         managedfile.File
		onDisk       bool
		times        int
		now          func() time.Time
		retry        bool
		setup        func(fs avfs.VFS) provider.FileState
		expect       func()
		validateFunc func(fs avfs.VFS, st provider.FileState, changed []bool, err error)
	}{
		{
			name: "when the file is staged, the copy step copies it, the record has its SHA-256 and the span its size",
			file: managedfile.File{Path: path, Mode: 0o644, Staged: &managedfile.Staged{
				Name: stagedName, Size: 4, SHA256: managedfile.Checksum([]byte("big\n")),
			}},
			setup: func(fs avfs.VFS) provider.FileState {
				s.Require().NoError(fs.MkdirAll(managedfile.Defaults.Staging, 0o700))
				s.Require().NoError(fs.WriteFile(
					managedfile.Defaults.Staging+"/"+stagedName, []byte("big\n"), 0o600))
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)),
				)

				return flaky(fs, 0)
			},
			validateFunc: func(fs avfs.VFS, st provider.FileState, changed []bool, err error) {
				s.Require().NoError(err)
				s.Equal([]bool{true}, changed)
				data, readErr := fs.ReadFile(path)
				s.Require().NoError(readErr)
				s.Equal("big\n", string(data))
				s.Equal(managedfile.Checksum([]byte("big\n")), saved(st).SHA256)
				// The write of the copy step is its child span.
				span := s.ended("file.copy")
				children := []string{}
				for _, c := range s.spans.Ended() {
					if c.Parent().SpanID() == span.SpanContext().SpanID() {
						children = append(children, c.Name())
					}
				}
				s.Equal([]string{"file.write"}, children)
				attrs := map[string]string{}
				for _, kv := range span.Attributes() {
					attrs[string(kv.Key)] = kv.Value.String()
				}
				s.Equal(map[string]string{
					"file.path": path, "file.size": "4", "file.changed": "true",
					"file.sha256": managedfile.Checksum([]byte("big\n")),
				}, attrs)
			},
		},
		{
			name: "when the staged file is not there, the copy fails and its span has the error",
			file: managedfile.File{Path: path, Staged: &managedfile.Staged{
				Name: stagedName, Size: 4, SHA256: managedfile.Checksum([]byte("big\n")),
			}},
			setup: func(fs avfs.VFS) provider.FileState {
				s.Require().NoError(fs.MkdirAll(managedfile.Defaults.Staging, 0o700))
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)),
				)

				return flaky(fs, 0)
			},
			validateFunc: func(_ avfs.VFS, _ provider.FileState, _ []bool, err error) {
				s.ErrorContains(err, "open the staged file")
				s.Equal(codes.Error, s.ended("file.copy").Status().Code)
			},
		},
		{
			name: "when the copy would keep less than free_disk of the settings, the step refuses it",
			file: managedfile.File{Path: path, Staged: &managedfile.Staged{
				Name: stagedName, Size: 4, SHA256: managedfile.Checksum([]byte("big\n")),
			}},
			setup: func(fs avfs.VFS) provider.FileState {
				cfg := managedfile.Defaults
				cfg.FreeDisk = 1 << 20
				internalbehavior.Lookup(managedfile.Name).SetSettings(cfg)
				managedfile.SetFreeSpace(
					func(avfs.VFS, string) (uint64, error) { return 1 << 20, nil },
				)
				s.Require().NoError(fs.MkdirAll(managedfile.Defaults.Staging, 0o700))
				s.Require().NoError(fs.WriteFile(
					managedfile.Defaults.Staging+"/"+stagedName, []byte("big\n"), 0o600))

				return flaky(fs, 0)
			},
			validateFunc: func(fs avfs.VFS, _ provider.FileState, _ []bool, err error) {
				s.ErrorIs(err, managedfile.ErrStaging)
				s.ErrorContains(err, "1048576 more free")
				_, statErr := fs.Stat(path)
				s.ErrorIs(statErr, os.ErrNotExist)
			},
		},
		{
			name: "when a secret is staged, it is refused",
			file: managedfile.File{Path: path, Secret: true, Staged: &managedfile.Staged{
				Name: stagedName, Size: 4, SHA256: managedfile.Checksum([]byte("big\n")),
			}},
			setup: func(avfs.VFS) provider.FileState { return s.state },
			validateFunc: func(_ avfs.VFS, _ provider.FileState, _ []bool, err error) {
				s.ErrorIs(err, managedfile.ErrSecretStaged)
			},
		},
		{
			name: "when the record cannot be encoded",
			file: managedfile.File{Path: path, Content: []byte("on\n"), Mode: 0o600},
			setup: func(avfs.VFS) provider.FileState {
				managedfile.SetMarshalJSON(failMarshal)

				return stored(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(_ avfs.VFS, _ provider.FileState, _ []bool, err error) {
				s.EqualError(err, "marshal state: cannot encode")
			},
		},
		{
			name: "when the record of a managed path cannot be encoded",
			file: managedfile.File{Path: path, Content: []byte("on\n"), Mode: 0o600},
			setup: func(avfs.VFS) provider.FileState {
				managedfile.SetMarshalJSON(failMarshal)

				return stored(record(managedfile.State{Path: path}), nil)
			},
			validateFunc: func(_ avfs.VFS, _ provider.FileState, _ []bool, err error) {
				s.EqualError(err, "marshal state: cannot encode")
			},
		},
		{
			name:  "when the state is local and the file is written two times, the second write changes nothing",
			file:  managedfile.File{Path: path, Content: []byte("on\n"), Mode: 0o600},
			times: 2,
			setup: func(fs avfs.VFS) provider.FileState {
				return localstate.New(fs, "/var/lib/osapi/state")
			},
			validateFunc: func(fs avfs.VFS, st provider.FileState, changed []bool, err error) {
				s.Require().NoError(err)
				s.Equal([]bool{true, false}, changed)
				data, err := fs.ReadFile(path)
				s.Require().NoError(err)
				s.Equal("on\n", string(data))
				e, err := st.KVGet(
					context.Background(),
					"file-state",
					managedfile.StateKey(machineID, path),
				)
				s.Require().NoError(err)
				s.Contains(string(e.Value()), path)
			},
		},
		{
			name:   "when the content is the same and the path has no record, it writes the record",
			file:   sameContent,
			onDisk: true,
			setup: func(fs avfs.VFS) provider.FileState {
				return flaky(fs, 0)
			},
			validateFunc: func(_ avfs.VFS, st provider.FileState, changed []bool, err error) {
				s.Require().NoError(err)
				s.Equal([]bool{true}, changed)
				s.Equal(map[string]string{"a": "b"}, saved(st).Metadata)
			},
		},
		{
			name: "when the path has no record, the record is written before the file, marked",
			file: sameContent,
			setup: func(fs avfs.VFS) provider.FileState {
				s.state.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
				gomock.InOrder(
					s.state.EXPECT().
						KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
						DoAndReturn(func(_ context.Context, _, _ string, v []byte) (uint64, error) {
							_, err := fs.Stat(path)
							s.ErrorIs(err, os.ErrNotExist)
							s.Contains(string(v), managedfile.Unapplied)

							return 1, nil
						}),
					s.state.EXPECT().
						KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
						DoAndReturn(func(_ context.Context, _, _ string, v []byte) (uint64, error) {
							_, err := fs.Stat(path)
							s.NoError(err)
							s.NotContains(string(v), managedfile.Unapplied)

							return 2, nil
						}),
				)

				return s.state
			},
			validateFunc: changedOnce(s),
		},
		{
			name: "when the file cannot be written, a path with no record gets an undeployed one",
			file: managedfile.File{Path: path, Content: []byte("on\n")},
			setup: func(fs avfs.VFS) provider.FileState {
				// A directory at the path cannot be written as a file.
				s.Require().NoError(fs.MkdirAll(path, 0o755))
				return flaky(fs, 0)
			},
			validateFunc: func(_ avfs.VFS, st provider.FileState, _ []bool, err error) {
				s.Error(err)
				e, err := st.KVGet(context.Background(), "file-state",
					managedfile.StateKey(machineID, path))
				s.Require().NoError(err)
				var got managedfile.State
				s.Require().NoError(json.Unmarshal(e.Value(), &got))
				s.NotEmpty(got.UndeployedAt)
				s.Empty(got.Metadata)
			},
		},
		{
			name: "when the file cannot be written, an undeployed record is put back as it was",
			file: managedfile.File{Path: path, Content: []byte("on\n")},
			setup: func(fs avfs.VFS) provider.FileState {
				// A directory at the path cannot be written as a file.
				s.Require().NoError(fs.MkdirAll(path, 0o755))
				st := flaky(fs, 0)
				_, err := st.KVPut(context.Background(), "file-state",
					managedfile.StateKey(machineID, path),
					record(managedfile.State{
						Path: path, UndeployedAt: "2026-11-22T00:00:00Z",
						Metadata: map[string]string{"a": "b"},
					}))
				s.Require().NoError(err)

				return st
			},
			validateFunc: func(_ avfs.VFS, st provider.FileState, _ []bool, err error) {
				s.Error(err)
				e, err := st.KVGet(context.Background(), "file-state",
					managedfile.StateKey(machineID, path))
				s.Require().NoError(err)
				var got managedfile.State
				s.Require().NoError(json.Unmarshal(e.Value(), &got))
				s.Equal("2026-11-22T00:00:00Z", got.UndeployedAt)
				s.Equal(map[string]string{"a": "b"}, got.Metadata)
			},
		},
		{
			name: "when the file cannot be written and the record cannot be put back, it says so",
			file: managedfile.File{Path: path, Content: []byte("on\n")},
			setup: func(fs avfs.VFS) provider.FileState {
				// A directory at the path cannot be written as a file.
				s.Require().NoError(fs.MkdirAll(path, 0o755))
				return flaky(fs, 2)
			},
			validateFunc: func(_ avfs.VFS, _ provider.FileState, _ []bool, err error) {
				s.ErrorContains(err, "put back the record of "+path+": store down")
			},
		},
		{
			name: "when the record of a path with no record cannot be written, the file is not written",
			file: managedfile.File{Path: path, Content: []byte("on\n")},
			setup: func(fs avfs.VFS) provider.FileState {
				return flaky(fs, 1)
			},
			validateFunc: func(fs avfs.VFS, _ provider.FileState, _ []bool, err error) {
				s.EqualError(err, "update state: store down")
				_, statErr := fs.Stat(path)
				s.ErrorIs(statErr, os.ErrNotExist)
			},
		},
		{
			name:   "when the content is the same and the record cannot be read, it does not change",
			file:   sameContent,
			onDisk: true,
			setup: func(avfs.VFS) provider.FileState {
				return stored([]byte("{"), nil)
			},
			validateFunc: unchanged(s),
		},
		{
			name:   "when the content is the same and the record is undeployed, it records the file",
			file:   sameContent,
			onDisk: true,
			setup: func(fs avfs.VFS) provider.FileState {
				st := flaky(fs, 0)
				_, err := st.KVPut(context.Background(), "file-state",
					managedfile.StateKey(machineID, path),
					record(managedfile.State{Path: path, UndeployedAt: "2026-11-22T00:00:00Z"}))
				s.Require().NoError(err)

				return st
			},
			validateFunc: func(_ avfs.VFS, st provider.FileState, changed []bool, err error) {
				s.Require().NoError(err)
				s.Equal([]bool{true}, changed)
				got := saved(st)
				s.Empty(got.UndeployedAt)
				s.Equal(map[string]string{"a": "b"}, got.Metadata)
			},
		},
		{
			name:   "when the record has the object as it is, it does not change",
			file:   object,
			onDisk: true,
			setup: func(avfs.VFS) provider.FileState {
				return stored(record(managedfile.State{
					Path: path, ObjectName: "a.tmpl", ContentType: "template", ObjectSHA256: "new",
				}), nil)
			},
			validateFunc: unchanged(s),
		},
		{
			name:   "when the object changed, the record gets its checksum",
			file:   object,
			onDisk: true,
			setup: func(avfs.VFS) provider.FileState {
				return stored(record(managedfile.State{
					Path: path, ObjectName: "a.tmpl", ContentType: "template", ObjectSHA256: "old",
				}), nil)
			},
			expect:       objectChanged("new"),
			validateFunc: changedOnce(s),
		},
		{
			name:   "when the record names another object, it changes",
			file:   object,
			onDisk: true,
			setup: func(avfs.VFS) provider.FileState {
				return stored(record(managedfile.State{
					Path: path, ObjectName: "b.tmpl", ContentType: "template", ObjectSHA256: "new",
				}), nil)
			},
			expect:       objectChanged("new"),
			validateFunc: changedOnce(s),
		},
		{
			name:   "when the record has another content type, it changes",
			file:   object,
			onDisk: true,
			setup: func(avfs.VFS) provider.FileState {
				return stored(record(managedfile.State{
					Path: path, ObjectName: "a.tmpl", ContentType: "raw", ObjectSHA256: "new",
				}), nil)
			},
			expect:       objectChanged("new"),
			validateFunc: changedOnce(s),
		},
		{
			name:   "when the record was written before object checksums, it gets one",
			file:   object,
			onDisk: true,
			setup: func(avfs.VFS) provider.FileState {
				return stored(record(managedfile.State{
					Path: path, ObjectName: "a.tmpl", ContentType: "template",
				}), nil)
			},
			expect:       objectChanged("new"),
			validateFunc: changedOnce(s),
		},
		{
			name:   "when the content is a secret, the record keeps no object checksum",
			file:   secret,
			onDisk: true,
			setup: func(avfs.VFS) provider.FileState {
				return stored(record(managedfile.State{
					Path: path, ObjectName: "a.tmpl", ContentType: "template",
				}), nil)
			},
			validateFunc: unchanged(s),
		},
		{
			name:   "when a caller marked the record, a write of the same content changes and drops the mark",
			file:   managedfile.File{Path: path, Content: []byte("on\n"), Metadata: meta},
			onDisk: true,
			setup: func(avfs.VFS) provider.FileState {
				return stored(record(managedfile.State{
					Path:   path,
					SHA256: "b6ac5bc39377e44ee783dff946f6703a994f5eb31a438e69dc0735b40060d2e8",
					Metadata: managedfile.MarkUnapplied(
						managedfile.UpdateInput{Metadata: meta},
					).Metadata,
				}), nil)
			},
			expect: func() {
				put(func(st managedfile.State) { s.Equal(meta, st.Metadata) })
			},
			validateFunc: changedOnce(s),
		},
		{
			name: "when the host gives a clock, the record has its time",
			file: managedfile.File{Path: path, Content: []byte("on\n")},
			now:  func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
			setup: func(fs avfs.VFS) provider.FileState {
				return localstate.New(fs, "/var/lib/osapi/state")
			},
			validateFunc: func(_ avfs.VFS, st provider.FileState, changed []bool, err error) {
				s.Require().NoError(err)
				s.Equal([]bool{true}, changed)
				e, err := st.KVGet(
					context.Background(),
					"file-state",
					managedfile.StateKey(machineID, path),
				)
				s.Require().NoError(err)
				var got managedfile.State
				s.Require().NoError(json.Unmarshal(e.Value(), &got))
				s.Equal("2026-01-02T03:04:05Z", got.DeployedAt)
			},
		},
		{
			name: "when the file has no mode, the file keeps the mode that it has",
			file: managedfile.File{Path: path, Content: []byte("on\n")},
			setup: func(fs avfs.VFS) provider.FileState {
				s.Require().NoError(fs.WriteFile(path, []byte("off\n"), 0o600))
				s.Require().NoError(fs.Chmod(path, 0o600))

				return flaky(fs, 0)
			},
			validateFunc: func(fs avfs.VFS, st provider.FileState, changed []bool, err error) {
				s.Require().NoError(err)
				s.Equal([]bool{true}, changed)
				info, err := fs.Stat(path)
				s.Require().NoError(err)
				s.Equal(os.FileMode(0o600), info.Mode().Perm())
				s.Equal("0600", saved(st).Mode)
			},
		},
		{
			name:  "when the record fails, a second call writes the record",
			file:  managedfile.File{Path: path, Content: []byte("on\n")},
			times: 2,
			setup: func(fs avfs.VFS) provider.FileState {
				// The record before the file is written, and the record after
				// it fails.
				return flaky(fs, 2)
			},
			retry: true,
			validateFunc: func(fs avfs.VFS, st provider.FileState, changed []bool, err error) {
				s.Require().NoError(err)
				s.Equal([]bool{true}, changed)
				data, err := fs.ReadFile(path)
				s.Require().NoError(err)
				s.Equal("on\n", string(data))
				s.NotContains(saved(st).Metadata, managedfile.Unapplied)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/etc/osapi", 0o755))
			if tc.onDisk {
				s.Require().NoError(fs.WriteFile(path, []byte("on\n"), 0o644))
			}
			st := tc.setup(fs)
			if tc.expect != nil {
				tc.expect()
			}
			p := managedfile.NewDebian(fs, st, "file-state", nil, machine)
			if tc.now != nil {
				built, err := behavior.Build(managedfile.Behavior, behavior.Host{
					Platform:        "debian",
					FS:              fs,
					FileState:       st,
					FileStateBucket: "file-state",
					MachineID:       machine,
					Now:             tc.now,
				})
				s.Require().NoError(err)
				p = built.(managedfile.Provider)
			}

			// The write runs inside a trace, as a job does, so its spans open.
			parent := trace.NewSpanContext(trace.SpanContextConfig{
				TraceID:    trace.TraceID{1},
				SpanID:     trace.SpanID{1},
				TraceFlags: trace.FlagsSampled,
			})
			ctx := trace.ContextWithSpanContext(context.Background(), parent)
			changed := make([]bool, 0, 2)
			var err error
			for range max(tc.times, 1) {
				var c bool
				c, err = p.Write(ctx, tc.file)
				if err != nil && !tc.retry {
					break
				}
				if err != nil {
					// A retry after the failed call runs the same write.
					continue
				}
				changed = append(changed, c)
			}

			tc.validateFunc(fs, st, changed, err)
		})
	}
}

// unchanged checks one write that worked and changed nothing.
func unchanged(
	s *DebianPublicTestSuite,
) func(avfs.VFS, provider.FileState, []bool, error) {
	return func(_ avfs.VFS, _ provider.FileState, changed []bool, err error) {
		s.Require().NoError(err)
		s.Equal([]bool{false}, changed)
	}
}

// changedOnce checks one write that worked and changed.
func changedOnce(
	s *DebianPublicTestSuite,
) func(avfs.VFS, provider.FileState, []bool, error) {
	return func(_ avfs.VFS, _ provider.FileState, changed []bool, err error) {
		s.Require().NoError(err)
		s.Equal([]bool{true}, changed)
	}
}

// TestRead: the record gives the checksum of the object
// that the file came from, so a caller that puts the file back keeps it.
func (s *DebianPublicTestSuite) TestRead() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the record gives the checksum of the object",
			validateFunc: func() {
				record, err := json.Marshal(managedfile.State{Path: path, ObjectSHA256: "abc"})
				s.Require().NoError(err)
				ctrl := gomock.NewController(s.T())
				state := providermocks.NewMockFileState(ctrl)
				entry := jobmocks.NewMockKeyValueEntry(ctrl)
				entry.EXPECT().Value().Return(record)
				state.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).Return(entry, nil)
				p := managedfile.NewDebian(memfs.New(), state, "file-state", nil, machine)

				got, err := p.Read(context.Background(), path)

				s.NoError(err)
				s.Equal("abc", got.ObjectSHA256)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestExists: a path that the agent cannot look at is an error, not a path
// with nothing at it.
func (s *DebianPublicTestSuite) TestExists() {
	tests := []struct {
		name         string
		onDisk       bool
		broken       bool
		validateFunc func(bool, error)
	}{
		{
			name:   "when a file is there, it exists",
			onDisk: true,
			validateFunc: func(got bool, err error) {
				s.Require().NoError(err)
				s.True(got)
			},
		},
		{
			name: "when nothing is there, it does not",
			validateFunc: func(got bool, err error) {
				s.Require().NoError(err)
				s.False(got)
			},
		},
		{
			name:   "when the path cannot be looked at, it fails",
			broken: true,
			validateFunc: func(got bool, err error) {
				s.EqualError(err, "stat "+path+": permission denied")
				s.False(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/etc/osapi", 0o755))
			if tc.onDisk {
				s.Require().NoError(fs.WriteFile(path, []byte("on\n"), 0o644))
			}
			var vfs avfs.VFS = fs
			if tc.broken {
				broken := failfs.New(fs)
				s.Require().NoError(broken.SetFailFunc(
					func(_ avfs.VFSBase, f avfs.FnVFS, _ *failfs.FailParam) error {
						if f == avfs.FnLstat {
							return errors.New("permission denied")
						}

						return nil
					}))
				vfs = broken
			}
			p := managedfile.NewDebian(vfs, s.state, "file-state", nil, machine)

			got, err := p.Exists(context.Background(), path)

			tc.validateFunc(got, err)
		})
	}
}

func (s *DebianPublicTestSuite) TestRemove() {
	tests := []struct {
		name    string
		record  []byte
		getErr  error
		marshal bool
		wantErr string
		wantIs  error
	}{
		{
			name:    "when the record cannot be encoded",
			marshal: true,
			wantErr: "marshal state: cannot encode",
		},
		{
			name:    "when the store cannot be read, the file stays and it fails",
			getErr:  errors.New("nats: timeout"),
			wantErr: "read state: nats: timeout",
		},
		{
			name:   "when the record cannot be read, it fails",
			record: []byte("{"),
			wantIs: managedfile.ErrUnreadable,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/etc/osapi", 0o755))
			s.Require().NoError(fs.WriteFile(path, []byte("on\n"), 0o644))
			record := tc.record
			if record == nil {
				var err error
				record, err = json.Marshal(managedfile.State{Path: path})
				s.Require().NoError(err)
			}
			var entry *jobmocks.MockKeyValueEntry
			if tc.getErr == nil {
				entry = jobmocks.NewMockKeyValueEntry(s.ctrl)
				entry.EXPECT().Value().Return(record)
			}
			s.state.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
				Return(entry, tc.getErr)
			if tc.marshal {
				managedfile.SetMarshalJSON(failMarshal)
			}
			p := managedfile.NewDebian(fs, s.state, "file-state", nil, machine)

			changed, err := p.Remove(context.Background(), path)

			s.False(changed)
			if tc.wantIs != nil {
				s.ErrorIs(err, tc.wantIs)
			} else {
				s.EqualError(err, tc.wantErr)
			}
			if !tc.marshal {
				_, statErr := fs.Stat(path)
				s.NoError(statErr)
			}
		})
	}
}

// TestStoreOutage: a store that cannot be read is an error, not a file
// that osapi does not manage.
func (s *DebianPublicTestSuite) TestStoreOutage() {
	outage := errors.New("nats: timeout")
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "Read fails and does not report the file as not managed",
			validateFunc: func() {
				s.state.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).Return(nil, outage)
				p := managedfile.NewDebian(memfs.New(), s.state, "file-state", nil, machine)

				_, err := p.Read(context.Background(), path)

				s.ErrorIs(err, outage)
				s.NotErrorIs(err, managedfile.ErrNotManaged)
			},
		},
		{
			name: "Write of the same content fails",
			validateFunc: func() {
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll("/etc/osapi", 0o755))
				s.Require().NoError(fs.WriteFile(path, []byte("on\n"), 0o644))
				s.state.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).Return(nil, outage)
				p := managedfile.NewDebian(fs, s.state, "file-state", nil, machine)

				changed, err := p.Write(
					context.Background(),
					managedfile.File{Path: path, Content: []byte("on\n")},
				)

				s.ErrorIs(err, outage)
				s.False(changed)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestDebianPublicTestSuite(t *testing.T) {
	suite.Run(t, new(DebianPublicTestSuite))
}

// store is the file-state store of a test, a map behind the generated mock.
func (s *DebianPublicTestSuite) store() map[string][]byte {
	kv := map[string][]byte{}
	s.state.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, _ string, key string) (jetstream.KeyValueEntry, error) {
			v, ok := kv[key]
			if !ok {
				return nil, jetstream.ErrKeyNotFound
			}
			e := jobmocks.NewMockKeyValueEntry(s.ctrl)
			e.EXPECT().Value().Return(v).AnyTimes()

			return e, nil
		})
	s.state.EXPECT().KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, _ string, key string, v []byte) (uint64, error) {
			kv[key] = v

			return 1, nil
		})

	return kv
}

// pendingJob is a job whose change began, as netplan begins one.
func (s *DebianPublicTestSuite) pendingJob() *rescue.Job {
	run := rescuemocks.NewMockRunner(s.ctrl)
	run.EXPECT().
		RunPrivilegedCmd(gomock.Any(), gomock.Any(), gomock.Any()).
		Return("", nil).
		AnyTimes()
	j := &rescue.Job{
		ID: "9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35", Delay: time.Minute,
		Store: rescue.NewAt(memfs.New(), run, rescue.Dir,
			func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }),
	}
	s.Require().NoError(j.Begin(context.Background(), "netplan", "update", nil))

	return j
}

func (s *DebianPublicTestSuite) TestPendingWrite() {
	tests := []struct {
		name         string
		managed      bool
		validateFunc func(managedfile.Record)
		// check, when set, is the whole check of the row.
		check func()
	}{
		{
			name:    "when osapi manages the file, the record keeps it and shows the change as pending",
			managed: true,
			validateFunc: func(r managedfile.Record) {
				s.Equal(checksum("old\n"), r.SHA256)
				s.False(r.Undeployed)
				s.Equal("9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35", r.PendingJob)
				s.Equal(checksum("new\n"), r.PendingSHA256)
				s.Equal("2026-01-01T00:01:00Z", r.PendingRescueAt)
			},
		},
		{
			name: "when the file is new, osapi does not manage it until the confirm",
			validateFunc: func(r managedfile.Record) {
				s.Empty(r.SHA256)
				s.True(r.Undeployed)
				s.Equal(checksum("new\n"), r.PendingSHA256)
			},
		},
		{
			name: "when the record cannot be read, the pending write is an error",
			check: func() {
				s.state.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, errors.New("timeout")).AnyTimes()
				p := managedfile.NewDebian(memfs.New(), s.state, "file-state", nil, machine)
				_, err := p.Write(rescue.WithJob(context.Background(), s.pendingJob()),
					managedfile.File{Path: path, Content: []byte("new\n")})
				s.ErrorContains(err, "read state: timeout")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.check != nil {
				tc.check()

				return
			}
			s.store()
			fs := memfs.New()
			p := managedfile.NewDebian(fs, s.state, "file-state", nil, machine)
			if tc.managed {
				_, err := p.Write(
					context.Background(),
					managedfile.File{Path: path, Content: []byte("old\n")},
				)
				s.Require().NoError(err)
			}
			ctx := rescue.WithJob(context.Background(), s.pendingJob())
			changed, err := p.Write(ctx, managedfile.File{Path: path, Content: []byte("new\n")})
			s.Require().NoError(err)
			s.True(changed)
			onDisk, err := fs.ReadFile(path)
			s.Require().NoError(err)
			s.Equal("new\n", string(onDisk))
			r, err := p.Read(context.Background(), path)
			s.Require().NoError(err)
			tc.validateFunc(r)
		})
	}
}

func (s *DebianPublicTestSuite) TestPendingRemove() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a removal is pending, the file goes and the record keeps it as managed",
			validateFunc: func() {
				s.store()
				fs := memfs.New()
				p := managedfile.NewDebian(fs, s.state, "file-state", nil, machine)
				_, err := p.Write(
					context.Background(),
					managedfile.File{Path: path, Content: []byte("old\n")},
				)
				s.Require().NoError(err)
				changed, err := p.Remove(rescue.WithJob(context.Background(), s.pendingJob()), path)
				s.Require().NoError(err)
				s.True(changed)
				r, err := p.Read(context.Background(), path)
				s.Require().NoError(err)
				s.False(r.Undeployed)
				s.True(r.PendingRemoval)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func checksum(
	content string,
) string {
	sum := sha256.Sum256([]byte(content))

	return hex.EncodeToString(sum[:])
}
