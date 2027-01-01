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

package atomicfile_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/atomicfile/mocks"
)

type AtomicPublicTestSuite struct {
	suite.Suite
}

func (s *AtomicPublicTestSuite) TestWrite() {
	const target = "/etc/app/app.conf"

	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	defer otel.SetTracerProvider(previous)
	// job is the span of the job that a traced row writes in.
	var job trace.Span
	newFS := func() avfs.VFS {
		vfs := memfs.New()
		s.Require().NoError(vfs.MkdirAll("/etc/app", 0o755))

		return vfs
	}

	tests := []struct {
		name    string
		setupFS func() avfs.VFS
		content []byte
		// traced writes inside the span of a job.
		traced       bool
		validateFunc func(avfs.VFS, error)
	}{
		{
			name:    "when it runs inside a trace, the write is a child span with the path and the size",
			setupFS: newFS,
			content: []byte("listen 80\n"),
			traced:  true,
			validateFunc: func(_ avfs.VFS, err error) {
				s.Require().NoError(err)
				span := recorder.Ended()[0]
				s.Equal("file.write", span.Name())
				s.Equal(job.SpanContext().SpanID(), span.Parent().SpanID())
				s.Equal(codes.Unset, span.Status().Code)
				got := map[string]string{}
				for _, kv := range span.Attributes() {
					got[string(kv.Key)] = kv.Value.String()
				}
				s.Equal(map[string]string{
					"file.path": target,
					"file.mode": "0600",
					"file.size": "10",
				}, got)
			},
		},
		{
			name:    "when a write inside a trace fails, it marks the span",
			setupFS: func() avfs.VFS { return memfs.New() },
			content: []byte("x"),
			traced:  true,
			validateFunc: func(_ avfs.VFS, err error) {
				s.Require().Error(err)
				s.Equal(codes.Error, recorder.Ended()[0].Status().Code)
			},
		},
		{
			name:    "when it runs outside a trace, it makes no span",
			setupFS: newFS,
			content: []byte("x"),
			validateFunc: func(_ avfs.VFS, err error) {
				s.Require().NoError(err)
				s.Empty(recorder.Ended())
			},
		},
		{
			name: "a new file is written with the requested mode",
			setupFS: func() avfs.VFS {
				vfs := memfs.New()
				s.Require().NoError(vfs.MkdirAll("/etc/app", 0o755))

				return vfs
			},
			content: []byte("listen 80\n"),
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().NoError(err)

				content, readErr := vfs.ReadFile(target)
				s.Require().NoError(readErr)
				s.Equal("listen 80\n", string(content))

				info, statErr := vfs.Stat(target)
				s.Require().NoError(statErr)
				s.Equal("-rw-------", info.Mode().Perm().String())
			},
		},
		{
			name: "an existing file is replaced rather than truncated",
			setupFS: func() avfs.VFS {
				vfs := memfs.New()
				s.Require().NoError(vfs.MkdirAll("/etc/app", 0o755))
				s.Require().NoError(vfs.WriteFile(target, []byte("listen 8080\n"), 0o644))

				return vfs
			},
			content: []byte("listen 80\n"),
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().NoError(err)

				content, readErr := vfs.ReadFile(target)
				s.Require().NoError(readErr)
				s.Equal("listen 80\n", string(content))
			},
		},
		{
			name: "the temp file cannot be created",
			setupFS: func() avfs.VFS {
				return failfsFailing(avfs.FnOpenFile)
			},
			content: []byte("listen 80\n"),
			validateFunc: func(_ avfs.VFS, err error) {
				s.Require().Error(err)
				s.Require().Contains(err.Error(), "create temp file")
			},
		},
		{
			name: "the content cannot be written",
			setupFS: func() avfs.VFS {
				return failfsFailing(avfs.FnFileWrite)
			},
			content: []byte("listen 80\n"),
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().Error(err)
				s.Require().Contains(err.Error(), "write temp file")
				s.assertNoLeftovers(vfs)
			},
		},
		{
			name: "the mode cannot be set",
			setupFS: func() avfs.VFS {
				return failfsFailing(avfs.FnFileChmod)
			},
			content: []byte("listen 80\n"),
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().Error(err)
				s.Require().Contains(err.Error(), "set mode on")
				s.assertNoLeftovers(vfs)
			},
		},
		{
			name: "the temp file cannot be closed",
			setupFS: func() avfs.VFS {
				return failfsFailing(avfs.FnFileClose)
			},
			content: []byte("listen 80\n"),
			validateFunc: func(_ avfs.VFS, err error) {
				s.Require().Error(err)
				s.Require().Contains(err.Error(), "close temp file")
			},
		},
		{
			name: "the rename over the target fails",
			setupFS: func() avfs.VFS {
				return failfsFailing(avfs.FnRename)
			},
			content: []byte("listen 80\n"),
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().Error(err)
				s.Require().Contains(err.Error(), "rename")
				s.assertNoLeftovers(vfs)

				// The target is untouched, which is the point of the rename.
				_, statErr := vfs.Stat(target)
				s.Require().Error(statErr)
			},
		},
		{
			name: "the temp file cannot be synced",
			setupFS: func() avfs.VFS {
				return failfsFailing(avfs.FnFileSync)
			},
			content: []byte("listen 80\n"),
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().Error(err)
				s.Require().Contains(err.Error(), "sync temp file")
				s.assertNoLeftovers(vfs)

				_, statErr := vfs.Stat(target)
				s.Require().Error(statErr)
			},
		},
		{
			name: "the directory cannot be opened to sync it",
			setupFS: func() avfs.VFS {
				return failfsWhen(func(fn avfs.FnVFS, fp *failfs.FailParam) bool {
					return fn == avfs.FnOpenFile && fp.Path == "/etc/app"
				})
			},
			content: []byte("listen 80\n"),
			validateFunc: func(_ avfs.VFS, err error) {
				s.Require().Error(err)
				s.Require().Contains(err.Error(), `sync directory "/etc/app"`)
			},
		},
		{
			name: "the directory cannot be synced",
			setupFS: func() avfs.VFS {
				syncs := 0

				return failfsWhen(func(fn avfs.FnVFS, _ *failfs.FailParam) bool {
					if fn != avfs.FnFileSync {
						return false
					}
					syncs++

					return syncs == 2
				})
			},
			content: []byte("listen 80\n"),
			validateFunc: func(_ avfs.VFS, err error) {
				s.Require().Error(err)
				s.Require().Contains(err.Error(), `sync directory "/etc/app"`)
			},
		},
		{
			name: "a filesystem that syncs a directory itself does it",
			setupFS: func() avfs.VFS {
				return s.syncingFS(nil)
			},
			content: []byte("listen 80\n"),
			validateFunc: func(_ avfs.VFS, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "a filesystem that syncs a directory itself fails",
			setupFS: func() avfs.VFS {
				return s.syncingFS(fmt.Errorf("injected"))
			},
			content: []byte("listen 80\n"),
			validateFunc: func(_ avfs.VFS, err error) {
				s.Require().Error(err)
				s.Require().Contains(err.Error(), `sync directory "/etc/app": injected`)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := tt.setupFS()
			recorder.Reset()
			ctx := context.Background()
			if tt.traced {
				ctx, job = tp.Tracer("test").Start(ctx, "job.process")
			}

			err := atomicfile.Write(ctx, vfs, target, tt.content, 0o600)
			if tt.traced {
				job.End()
			}
			tt.validateFunc(vfs, err)
		})
	}
}

// target is the file that the span tests change.
const target = "/etc/app/app.conf"

// withFile is a file system that has target.
func withFile() avfs.VFS {
	vfs := memfs.New()
	_ = vfs.MkdirAll("/etc/app", 0o755)
	_ = vfs.WriteFile(target, []byte("x"), 0o644)

	return vfs
}

// spanOp is a row of a test of a change to one file, which writes a span.
type spanOp struct {
	name string
	op   func(context.Context) error
	// noTrace runs op outside a trace.
	noTrace  bool
	wantSpan string
	want     map[string]string
	wantErr  bool
	wantCode codes.Code
}

// runSpanOps runs each row, and checks the error and the span of its op.
func (s *AtomicPublicTestSuite) runSpanOps(
	tests []spanOp,
) {
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	s.T().Cleanup(func() { otel.SetTracerProvider(previous) })

	for _, tt := range tests {
		s.Run(tt.name, func() {
			recorder.Reset()
			ctx := context.Background()
			var job trace.Span
			if !tt.noTrace {
				ctx, job = tp.Tracer("test").Start(ctx, "job.process")
			}

			err := tt.op(ctx)
			if job != nil {
				job.End()
			}

			if tt.wantErr {
				s.Require().Error(err)
			} else {
				s.Require().NoError(err)
			}
			if tt.noTrace {
				s.Empty(recorder.Ended())

				return
			}
			span := recorder.Ended()[0]
			s.Equal(tt.wantSpan, span.Name())
			got := map[string]string{}
			for _, kv := range span.Attributes() {
				got[string(kv.Key)] = kv.Value.String()
			}
			s.Equal(tt.want, got)
			s.Equal(tt.wantCode, span.Status().Code)
		})
	}
}

func (s *AtomicPublicTestSuite) TestStream() {
	const target = "/etc/app/app.conf"

	previous := otel.GetTracerProvider()
	defer otel.SetTracerProvider(previous)
	errFill := errors.New("the copy does not match")

	tests := []struct {
		name         string
		fill         func(w io.Writer) error
		validateFunc func(avfs.VFS, error, sdktrace.ReadOnlySpan)
	}{
		{
			name: "when fill writes the content, path has it and the span has the size",
			fill: func(w io.Writer) error {
				_, err := io.Copy(w, strings.NewReader("listen 80\n"))

				return err
			},
			validateFunc: func(vfs avfs.VFS, err error, span sdktrace.ReadOnlySpan) {
				s.Require().NoError(err)
				got, err := vfs.ReadFile(target)
				s.Require().NoError(err)
				s.Equal("listen 80\n", string(got))
				s.Equal("file.write", span.Name())
				attrs := map[string]string{}
				for _, kv := range span.Attributes() {
					attrs[string(kv.Key)] = kv.Value.String()
				}
				s.Equal("10", attrs["file.size"])
			},
		},
		{
			name: "when fill fails, path keeps its file and no temporary file stays",
			fill: func(w io.Writer) error {
				_, _ = w.Write([]byte("half"))

				return errFill
			},
			validateFunc: func(vfs avfs.VFS, err error, span sdktrace.ReadOnlySpan) {
				s.ErrorIs(err, errFill)
				got, readErr := vfs.ReadFile(target)
				s.Require().NoError(readErr)
				s.Equal("old\n", string(got))
				entries, readErr := vfs.ReadDir("/etc/app")
				s.Require().NoError(readErr)
				s.Len(entries, 1)
				s.Equal(codes.Error, span.Status().Code)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			vfs := memfs.New()
			s.Require().NoError(vfs.MkdirAll("/etc/app", 0o755))
			s.Require().NoError(vfs.WriteFile(target, []byte("old\n"), 0o644))
			ctx, job := otel.Tracer("test").Start(context.Background(), "job")

			err := atomicfile.Stream(ctx, vfs, target, 10, 0o600, tc.fill)
			job.End()

			tc.validateFunc(vfs, err, recorder.Ended()[0])
		})
	}
}

func (s *AtomicPublicTestSuite) TestRemove() {
	s.runSpanOps([]spanOp{
		{
			name:     "Remove deletes the file in a file.remove span",
			op:       func(ctx context.Context) error { return atomicfile.Remove(ctx, withFile(), target) },
			wantSpan: "file.remove",
			want:     map[string]string{"file.path": target},
		},
		{
			name:     "Remove of a missing file returns the error, and the span is not failed",
			op:       func(ctx context.Context) error { return atomicfile.Remove(ctx, memfs.New(), target) },
			wantSpan: "file.remove",
			want:     map[string]string{"file.path": target},
			wantErr:  true,
		},
		{
			name:    "outside a trace makes no span",
			op:      func(ctx context.Context) error { return atomicfile.Remove(ctx, withFile(), target) },
			noTrace: true,
		},
	})
}

func (s *AtomicPublicTestSuite) TestChmod() {
	s.runSpanOps([]spanOp{
		{
			name:     "Chmod sets the mode in a file.chmod span",
			op:       func(ctx context.Context) error { return atomicfile.Chmod(ctx, withFile(), target, 0o600) },
			wantSpan: "file.chmod",
			want:     map[string]string{"file.path": target, "file.mode": "0600"},
		},
		{
			name:     "Chmod of a missing file fails the span",
			op:       func(ctx context.Context) error { return atomicfile.Chmod(ctx, memfs.New(), target, 0o600) },
			wantSpan: "file.chmod",
			want:     map[string]string{"file.path": target, "file.mode": "0600"},
			wantErr:  true,
			wantCode: codes.Error,
		},
	})
}

func (s *AtomicPublicTestSuite) TestChown() {
	s.runSpanOps([]spanOp{
		{
			name:     "Chown sets the owner in a file.chown span",
			op:       func(ctx context.Context) error { return atomicfile.Chown(ctx, withFile(), target, 7, 8) },
			wantSpan: "file.chown",
			want:     map[string]string{"file.path": target, "file.uid": "7", "file.gid": "8"},
		},
	})
}

func (s *AtomicPublicTestSuite) TestReplace() {
	const target = "/etc/app/app.conf"

	tests := []struct {
		name         string
		setupFS      func() avfs.VFS
		validateFunc func(avfs.VFS, error)
	}{
		{
			name: "when the file is there, it keeps its mode, owner and group",
			setupFS: func() avfs.VFS {
				vfs := memfs.New()
				s.Require().NoError(vfs.MkdirAll("/etc/app", 0o755))
				s.Require().NoError(vfs.WriteFile(target, []byte("listen 8080\n"), 0o640))
				s.Require().NoError(vfs.Chown(target, 42, 43))

				return vfs
			},
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().NoError(err)
				content, readErr := vfs.ReadFile(target)
				s.Require().NoError(readErr)
				s.Equal("listen 80\n", string(content))
				info, statErr := vfs.Stat(target)
				s.Require().NoError(statErr)
				s.Equal("-rw-r-----", info.Mode().Perm().String())
				sys := vfs.ToSysStat(info)
				s.Equal(42, sys.Uid())
				s.Equal(43, sys.Gid())
				s.assertNoLeftovers(vfs)
			},
		},
		{
			name: "when the file is not there",
			setupFS: func() avfs.VFS {
				vfs := memfs.New()
				s.Require().NoError(vfs.MkdirAll("/etc/app", 0o755))

				return vfs
			},
			validateFunc: func(_ avfs.VFS, err error) {
				s.ErrorContains(err, "stat")
			},
		},
		{
			name: "when the path is a directory",
			setupFS: func() avfs.VFS {
				vfs := memfs.New()
				s.Require().NoError(vfs.MkdirAll(target, 0o755))

				return vfs
			},
			validateFunc: func(_ avfs.VFS, err error) {
				s.ErrorContains(err, "is not a regular file")
			},
		},
		{
			name: "when the file cannot be opened to read its label",
			setupFS: func() avfs.VFS {
				return failingWith(avfs.FnOpenFile, target)
			},
			validateFunc: func(_ avfs.VFS, err error) {
				s.ErrorContains(err, "open")
			},
		},
		{
			name: "when the label of the file cannot be read, it is the error",
			setupFS: func() avfs.VFS {
				atomicfile.SetLabelOf(func(avfs.File) ([]byte, error) {
					return nil, errors.New("no xattr")
				})

				return withFile()
			},
			validateFunc: func(_ avfs.VFS, err error) {
				s.ErrorContains(err, `read the label of "/etc/app/app.conf": no xattr`)
			},
		},
		{
			name: "when the owner cannot be set",
			setupFS: func() avfs.VFS {
				return failingWith(avfs.FnFileChown, target)
			},
			validateFunc: func(vfs avfs.VFS, err error) {
				s.ErrorContains(err, "set owner")
				s.assertNoLeftovers(vfs)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := tt.setupFS()
			err := atomicfile.Replace(context.Background(), vfs, target, []byte("listen 80\n"))
			tt.validateFunc(vfs, err)
		})
	}
}

// TearDownSubTest puts back the read of a label that a row replaced.
func (s *AtomicPublicTestSuite) TearDownSubTest() {
	atomicfile.ResetLabelOf()
}

// assertNoLeftovers checks that a failed write left no temporary file behind.
func (s *AtomicPublicTestSuite) assertNoLeftovers(
	vfs avfs.VFS,
) {
	entries, err := vfs.ReadDir("/etc/app")
	s.Require().NoError(err)

	for _, e := range entries {
		s.NotContains(e.Name(), ".osapi-")
	}
}

// failfsFailing returns a filesystem where one operation fails and the rest
// behave normally.
func failfsFailing(
	failing avfs.FnVFS,
) avfs.VFS {
	vfs := failfs.New(memfs.New())
	_ = vfs.MkdirAll("/etc/app", 0o755)

	_ = vfs.SetFailFunc(func(
		_ avfs.VFSBase,
		fn avfs.FnVFS,
		_ *failfs.FailParam,
	) error {
		if fn == failing {
			return fmt.Errorf("injected %v error", fn)
		}

		return nil
	})

	return vfs
}

// syncingFS is a filesystem with /etc/app that syncs a directory itself, as
// the guard of a privileged step does, and expects one sync of /etc/app,
// which returns err.
func (s *AtomicPublicTestSuite) syncingFS(
	err error,
) avfs.VFS {
	vfs := memfs.New()
	s.Require().NoError(vfs.MkdirAll("/etc/app", 0o755))
	syncer := mocks.NewMockDirSyncer(gomock.NewController(s.T()))
	syncer.EXPECT().SyncDir("/etc/app").Return(err)

	return &rowFS{VFS: vfs, MockDirSyncer: syncer}
}

// rowFS is a filesystem that syncs a directory through its MockDirSyncer.
type rowFS struct {
	avfs.VFS
	*mocks.MockDirSyncer
}

// failfsWhen returns a filesystem where an operation fails when fails says
// so, and the rest behave normally.
func failfsWhen(
	fails func(avfs.FnVFS, *failfs.FailParam) bool,
) avfs.VFS {
	vfs := failfs.New(memfs.New())
	_ = vfs.MkdirAll("/etc/app", 0o755)

	_ = vfs.SetFailFunc(func(
		_ avfs.VFSBase,
		fn avfs.FnVFS,
		fp *failfs.FailParam,
	) error {
		if fails(fn, fp) {
			return fmt.Errorf("injected %v error", fn)
		}

		return nil
	})

	return vfs
}

// failingWith is failfsFailing with a file at path, written before the
// operation starts to fail.
func failingWith(
	failing avfs.FnVFS,
	path string,
) avfs.VFS {
	base := memfs.New()
	_ = base.MkdirAll("/etc/app", 0o755)
	_ = base.WriteFile(path, []byte("x\n"), 0o644)
	vfs := failfs.New(base)
	_ = vfs.SetFailFunc(func(
		_ avfs.VFSBase,
		fn avfs.FnVFS,
		_ *failfs.FailParam,
	) error {
		if fn == failing {
			return fmt.Errorf("injected %v error", fn)
		}

		return nil
	})

	return vfs
}

// In order for `go test` to run this suite, we need to create
// a normal test function and pass our suite to suite.Run.
func TestAtomicPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AtomicPublicTestSuite))
}
