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

package file_test

import (
	"context"
	"errors"
	"io"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	mfmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	objmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type LinuxPublicTestSuite struct {
	suite.Suite

	ctrl    *gomock.Controller
	objects *objmocks.MockProvider
	files   *mfmocks.MockProvider
	vfs     avfs.VFS
}

func (s *LinuxPublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.objects = objmocks.NewMockProvider(s.ctrl)
	s.files = mfmocks.NewMockProvider(s.ctrl)
}

func (s *LinuxPublicTestSuite) TearDownTest() {
	s.ctrl.Finish()
}

// TestNewLinux: an agent with no file state or no object store has no
// nil provider to call, so a method returns an error and does not panic.
func (s *LinuxPublicTestSuite) TestNewLinux() {
	hostname := "web-01"
	tests := []struct {
		name         string
		required     map[string]any
		setup        func()
		validateFunc func(file.Provider, error)
	}{
		{
			name:     "when managedfile has no provider, file is unsupported",
			required: map[string]any{object.Behavior.Name(): s.objects},
			validateFunc: func(_ file.Provider, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
		{
			name:     "when there is no object store, a deploy of an object is unsupported",
			required: map[string]any{managedfile.Behavior.Name(): s.files},
			validateFunc: func(p file.Provider, err error) {
				s.Require().NoError(err)
				s.NotPanics(func() {
					_, err = p.Deploy(context.Background(), file.UpdateInput{
						ObjectName: "a", Path: "/etc/a",
					})
				})
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
		{
			name:     "when there is no object store, a deploy of content is written",
			required: map[string]any{managedfile.Behavior.Name(): s.files},
			setup: func() {
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil)
			},
			validateFunc: func(p file.Provider, err error) {
				s.Require().NoError(err)
				r, err := p.Deploy(context.Background(), file.UpdateInput{
					Content: "x\n", Path: "/etc/a",
				})
				s.Require().NoError(err)
				s.True(r.Changed)
			},
		},
		{
			name:     "when the host is renamed after the build, a template renders the new name",
			required: map[string]any{managedfile.Behavior.Name(): s.files},
			setup: func() {
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, f managedfile.File) (bool, error) {
						s.Equal("web-02", string(f.Content))

						return true, nil
					})
			},
			validateFunc: func(p file.Provider, err error) {
				s.Require().NoError(err)
				_, err = p.Deploy(context.Background(), file.UpdateInput{
					Content: "{{ .Hostname }}", Path: "/etc/a", ContentType: "template",
				})
				s.NoError(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.setup != nil {
				tc.setup()
			}
			hostname = "web-01"
			p, err := internalbehavior.Lookup(file.Behavior.Name()).
				Provider(internalbehavior.PlatformLinux, behavior.Host{
					FS:       memfs.New(),
					Required: tc.required,
					Hostname: func() string { return hostname },
				})
			// A rename after the build reaches the next deploy.
			hostname = "web-02"
			fp, _ := p.(file.Provider)
			tc.validateFunc(fp, err)
		})
	}
}

// big is a content that is longer than managedfile.MaxContent.
var big = strings.Repeat("0123456789abcdef", managedfile.MaxContent/16+1)

// stream is the object name with content as a stream, of content type ct.
func stream(
	name string,
	content string,
	ct types.ContentType,
) object.Object {
	return object.Stream(name, int64(len(content)), ct, io.NopCloser(strings.NewReader(content)))
}

// stagedPath is the path of the staged file name in the default staging
// directory.
func stagedPath(
	name string,
) string {
	return filepath.Join("/var/lib/osapi/agent/staging", name)
}

func (s *LinuxPublicTestSuite) TestDeploy() {
	tests := []struct {
		name         string
		in           file.UpdateInput
		facts        *types.Facts
		setup        func()
		validateFunc func(file.UpdateResult, error)
	}{
		{
			name: "when the object has no content type it is written as it is",
			in:   file.UpdateInput{ObjectName: "a", Path: "/etc/a"},
			setup: func() {
				s.objects.EXPECT().
					Open(gomock.Any(), "a").
					Return(stream("a", "x\n", ""), nil)
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, f managedfile.File) (bool, error) {
						s.Equal(types.ContentRaw, f.ContentType)
						s.Equal(managedfile.Checksum([]byte("x\n")), f.ObjectSHA256)
						s.Equal("a", f.Object)
						s.Equal("x\n", string(f.Content))

						return true, nil
					})
			},
			validateFunc: func(r file.UpdateResult, err error) {
				s.Require().NoError(err)
				s.Equal(file.UpdateResult{
					Path:    "/etc/a",
					SHA256:  "73cb3858a687a8494ca3323053016282f3dad39d42cf62ca4e79dda2aac7d9ac",
					Changed: true,
				}, r)
			},
		},
		{
			name:  "when a template reads the facts it renders them",
			in:    file.UpdateInput{ObjectName: "t", Path: "/etc/t", ContentType: "template"},
			facts: &types.Facts{Architecture: "arm64"},
			setup: func() {
				s.objects.EXPECT().Open(gomock.Any(), "t").
					Return(stream("t", `{{ .Fact "arch" }}`, ""), nil)
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, f managedfile.File) (bool, error) {
						s.Equal("arm64", string(f.Content))
						s.Equal(managedfile.Checksum([]byte(`{{ .Fact "arch" }}`)), f.ObjectSHA256)

						return false, nil
					})
			},
			validateFunc: func(r file.UpdateResult, err error) {
				s.Require().NoError(err)
				s.Equal(
					file.UpdateResult{
						Path:   "/etc/t",
						SHA256: "f69162950f235e3cdbbad33f1f912d1a504be90d8a37d002c735d6f3e3882265",
					},
					r,
				)
			},
		},
		{
			name: "when the host is renamed after the provider is made, a template renders the new name",
			in: file.UpdateInput{
				Content:     "{{ .Hostname }}",
				Path:        "/etc/t",
				ContentType: "template",
			},
			setup: func() {
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, f managedfile.File) (bool, error) {
						s.Equal("web-02", string(f.Content))

						return true, nil
					})
			},
			validateFunc: func(_ file.UpdateResult, err error) { s.NoError(err) },
		},
		{
			name: "when the object is not there it fails",
			in:   file.UpdateInput{ObjectName: "a", Path: "/etc/a"},
			setup: func() {
				s.objects.EXPECT().
					Open(gomock.Any(), "a").
					Return(object.Object{}, errors.New("not found"))
			},
			validateFunc: func(_ file.UpdateResult, err error) { s.ErrorContains(err, "not found") },
		},
		{
			name: "when the template does not render it fails",
			in:   file.UpdateInput{ObjectName: "t", Path: "/etc/t", ContentType: "template"},
			setup: func() {
				s.objects.EXPECT().
					Open(gomock.Any(), "t").
					Return(stream("t", "{{ .Vars.missing }}", ""), nil)
			},
			validateFunc: func(_ file.UpdateResult, err error) { s.ErrorContains(err, "render template") },
		},
		{
			name: "when the write fails it fails",
			in:   file.UpdateInput{ObjectName: "a", Path: "/etc/a"},
			setup: func() {
				s.objects.EXPECT().
					Open(gomock.Any(), "a").
					Return(stream("a", "x", ""), nil)
				s.files.EXPECT().
					Write(gomock.Any(), gomock.Any()).
					Return(false, errors.New("disk full"))
			},
			validateFunc: func(_ file.UpdateResult, err error) { s.ErrorContains(err, "disk full") },
		},
		{
			name: "when the object is larger than the inline step it goes through a staged file",
			in:   file.UpdateInput{ObjectName: "big", Path: "/opt/big.bin"},
			setup: func() {
				s.objects.EXPECT().Open(gomock.Any(), "big").Return(stream("big", big, ""), nil)
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, f managedfile.File) (bool, error) {
						s.Empty(f.Content)
						s.Require().NotNil(f.Staged)
						s.Equal(int64(len(big)), f.Staged.Size)
						s.Equal(managedfile.Checksum([]byte(big)), f.Staged.SHA256)
						s.Equal(f.Staged.SHA256, f.ObjectSHA256)
						s.Len(f.Staged.Name, 32)
						staged, err := s.vfs.ReadFile(stagedPath(f.Staged.Name))
						s.Require().NoError(err)
						s.Equal(big, string(staged))

						return true, nil
					})
			},
			validateFunc: func(r file.UpdateResult, err error) {
				s.Require().NoError(err)
				s.Equal(managedfile.Checksum([]byte(big)), r.SHA256)
				entries, err := s.vfs.ReadDir(stagedPath(""))
				s.Require().NoError(err)
				// The write removes its staged file at its end.
				s.Empty(entries)
			},
		},
		{
			name: "when content in the input is larger than the inline step it is staged",
			in:   file.UpdateInput{Content: big, Path: "/opt/big.bin"},
			setup: func() {
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, f managedfile.File) (bool, error) {
						s.Require().NotNil(f.Staged)
						s.Empty(f.ObjectSHA256)

						return true, nil
					})
			},
			validateFunc: func(_ file.UpdateResult, err error) { s.NoError(err) },
		},
		{
			name: "when a template is longer than 1 MiB it is refused before a render",
			in:   file.UpdateInput{ObjectName: "t", Path: "/etc/t", ContentType: "template"},
			setup: func() {
				s.objects.EXPECT().Open(gomock.Any(), "t").
					Return(stream("t", strings.Repeat("a", 1<<20+1), ""), nil)
			},
			validateFunc: func(_ file.UpdateResult, err error) { s.ErrorIs(err, file.ErrTemplateSize) },
		},
		{
			name: "when the template does not read it fails",
			in:   file.UpdateInput{ObjectName: "t", Path: "/etc/t", ContentType: "template"},
			setup: func() {
				s.objects.EXPECT().Open(gomock.Any(), "t").Return(object.Stream("t", 1, "",
					io.NopCloser(iotest.ErrReader(errors.New("digest mismatch")))), nil)
			},
			validateFunc: func(_ file.UpdateResult, err error) { s.ErrorContains(err, "read the template") },
		},
		{
			name: "when the stream fails at its end the write does not happen",
			in:   file.UpdateInput{ObjectName: "a", Path: "/etc/a"},
			setup: func() {
				s.objects.EXPECT().Open(gomock.Any(), "a").Return(object.Stream("a", 1, "",
					io.NopCloser(iotest.ErrReader(errors.New("digest mismatch")))), nil)
			},
			validateFunc: func(_ file.UpdateResult, err error) { s.ErrorContains(err, "digest mismatch") },
		},
		{
			name: "when a rendered template is larger than the inline step it is staged",
			in: file.UpdateInput{
				ObjectName: "t", Path: "/etc/t", ContentType: "template",
				Vars: map[string]string{"n": big},
			},
			setup: func() {
				s.objects.EXPECT().
					Open(gomock.Any(), "t").
					Return(stream("t", "{{ .Vars.n }}", ""), nil)
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, f managedfile.File) (bool, error) {
						s.Require().NotNil(f.Staged)
						s.Equal(managedfile.Checksum([]byte(big)), f.Staged.SHA256)
						s.Equal(managedfile.Checksum([]byte("{{ .Vars.n }}")), f.ObjectSHA256)

						return true, nil
					})
			},
			validateFunc: func(_ file.UpdateResult, err error) { s.NoError(err) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			name := "web-01"
			s.vfs = memfs.New()
			p := file.NewLinux(s.objects, s.files, s.vfs,
				func() string { return name }, tc.facts)
			// A rename after the build reaches the next deploy.
			name = "web-02"
			tc.validateFunc(p.Deploy(context.Background(), tc.in))
		})
	}
}

func (s *LinuxPublicTestSuite) TestUndeploy() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the remove fails, it fails",
			validateFunc: func() {
				s.files.EXPECT().Remove(gomock.Any(), "/etc/a").Return(false, errors.New("busy"))
				p := file.NewLinux(s.objects, s.files, memfs.New(), nil, nil)
				_, err := p.Undeploy(context.Background(), "/etc/a")
				s.ErrorContains(err, "busy")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *LinuxPublicTestSuite) TestStatus() {
	// changedSum is the SHA-256 of "changed by hand\n".
	const changedSum = "8b1fe4acbee7d967e7d593909a3d51d1c11de1d41b87a2b6f2e06a898dfe364d"
	const (
		statusPasswd = "root:x:0:0:root:/root:/bin/bash\nalice:x:1000:1000::/home/alice:/bin/sh\n"
		statusGroup  = "root:x:0:\nalice:x:1000:\n"
	)
	tests := []struct {
		name   string
		onDisk string
		dir    bool
		noRead bool
		// path is the path of the file, /etc/a when it is empty.
		path string
		// noAccounts makes /etc/passwd a directory, so the read of the
		// accounts fails.
		noAccounts bool
		record     managedfile.Record
		recordErr  error
		wantState  string
		// wantSHA is the SHA-256 of the status, checked when path is set.
		wantSHA string
		wantErr string
	}{
		{
			name:   "when the file changed after the deploy it drifted",
			onDisk: "changed by hand\n",
			record: managedfile.Record{
				SHA256: "0083dacc561dfd01081d8554269e201f4b60fe597ab9892977bfde81da46ef60",
			},
			wantState: file.Drifted,
		},
		{
			name:   "when the file has the content, the mode and the owner of the record it is in sync",
			onDisk: "changed by hand\n",
			record: managedfile.Record{
				SHA256: changedSum,
				Mode:   "0644",
				Owner:  "root",
				Group:  "root",
			},
			wantState: file.InSync,
		},
		{
			name:      "when the record kept the owner and the mode, the content decides",
			onDisk:    "changed by hand\n",
			record:    managedfile.Record{SHA256: changedSum},
			wantState: file.InSync,
		},
		{
			name:      "when the mode of the file changed after the deploy it drifted",
			onDisk:    "changed by hand\n",
			record:    managedfile.Record{SHA256: changedSum, Mode: "0600"},
			wantState: file.Drifted,
		},
		{
			name:      "when the owner of the file changed after the deploy it drifted",
			onDisk:    "changed by hand\n",
			record:    managedfile.Record{SHA256: changedSum, Mode: "0644", Owner: "alice"},
			wantState: file.Drifted,
		},
		{
			name:      "when the group of the file changed after the deploy it drifted",
			onDisk:    "changed by hand\n",
			record:    managedfile.Record{SHA256: changedSum, Mode: "0644", Group: "alice"},
			wantState: file.Drifted,
		},
		{
			name:      "when the host has no owner of the record it drifted",
			onDisk:    "changed by hand\n",
			record:    managedfile.Record{SHA256: changedSum, Owner: "bob"},
			wantState: file.Drifted,
		},
		{
			name:      "when the host has no group of the record it drifted",
			onDisk:    "changed by hand\n",
			record:    managedfile.Record{SHA256: changedSum, Group: "bob"},
			wantState: file.Drifted,
		},
		{
			name:       "when the accounts of the host cannot be read it fails",
			onDisk:     "changed by hand\n",
			noAccounts: true,
			record:     managedfile.Record{SHA256: changedSum, Owner: "bob"},
			wantErr:    "read the owner of /etc/a: owner bob: read the accounts: ",
		},
		{
			name:   "when a change of it waits for the confirm it is pending, not drifted",
			onDisk: "changed by hand\n",
			record: managedfile.Record{
				SHA256: "old", PendingJob: "job-1", PendingSHA256: "new",
			},
			wantState: file.Pending,
		},
		{
			name:      "when its pending removal took the file it is pending",
			record:    managedfile.Record{SHA256: "old", PendingJob: "job-1", PendingRemoval: true},
			wantState: file.Pending,
		},
		{
			name:      "when osapi undeployed it and it is gone it is missing",
			record:    managedfile.Record{Undeployed: true},
			wantState: file.Missing,
		},
		{
			name:      "when osapi has no record of it and nothing is there it is missing",
			recordErr: managedfile.ErrNotManaged,
			wantState: file.Missing,
		},
		{
			name:      "when osapi has no record of a file that is there it is unmanaged",
			onDisk:    "by hand\n",
			noRead:    true,
			recordErr: managedfile.ErrNotManaged,
			wantState: file.Unmanaged,
		},
		{
			name:      "when osapi has no record of a directory, it does not say that it is one",
			dir:       true,
			noRead:    true,
			recordErr: managedfile.ErrNotManaged,
			wantState: file.Unmanaged,
		},
		{
			name:      "when osapi did not deploy a root-only file, such as /etc/shadow, it does not read it",
			onDisk:    "root:*:19000:0:99999:7:::\n",
			noRead:    true,
			recordErr: managedfile.ErrNotManaged,
			wantState: file.Unmanaged,
		},
		{
			name:      "when osapi undeployed a file that is still there, it does not read it",
			onDisk:    "x\n",
			noRead:    true,
			record:    managedfile.Record{SHA256: "x", Undeployed: true},
			wantState: file.Unmanaged,
		},
		{
			name:    "when a deployed path is now a directory it is refused",
			dir:     true,
			record:  managedfile.Record{SHA256: "x"},
			wantErr: "/etc/a: a directory, not a file: invalid input",
		},
		{
			name:      "when the record is there and the file is gone it is missing",
			record:    managedfile.Record{SHA256: "x"},
			wantState: file.Missing,
		},
		{
			name:   "when a deployed file is under a directory that only root searches, it is read as root",
			onDisk: "changed by hand\n",
			record: managedfile.Record{
				SHA256: "0083dacc561dfd01081d8554269e201f4b60fe597ab9892977bfde81da46ef60",
			},
			wantState: file.Drifted,
		},
		{
			name:   "when a deployed file that only root can read matches the record, it is in sync",
			path:   "/etc/ssl/private/a.key",
			onDisk: "changed by hand\n",
			record: managedfile.Record{
				SHA256: changedSum,
				Mode:   "0644",
				Owner:  "root",
				Group:  "root",
			},
			wantState: file.InSync,
			wantSHA:   changedSum,
		},
		{
			name:   "when a deployed file that only root can read changed, it drifted, with no SHA-256",
			path:   "/etc/ssl/private/a.key",
			onDisk: "changed by hand\n",
			record: managedfile.Record{
				SHA256: "0083dacc561dfd01081d8554269e201f4b60fe597ab9892977bfde81da46ef60",
			},
			wantState: file.Drifted,
		},
		{
			name:      "when the record cannot be read it fails",
			recordErr: managedfile.ErrUnreadable,
			wantErr:   "record unreadable",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/etc", 0o755))
			if tc.noAccounts {
				s.Require().NoError(fs.MkdirAll("/etc/passwd", 0o755))
			} else {
				s.Require().NoError(fs.WriteFile("/etc/passwd", []byte(statusPasswd), 0o644))
			}
			s.Require().NoError(fs.WriteFile("/etc/group", []byte(statusGroup), 0o644))
			p := tc.path
			if p == "" {
				p = "/etc/a"
			}
			s.Require().NoError(fs.MkdirAll(path.Dir(p), 0o755))
			if tc.onDisk != "" {
				s.Require().NoError(fs.WriteFile(p, []byte(tc.onDisk), 0o644))
			}
			if tc.dir {
				s.Require().NoError(fs.MkdirAll(p, 0o755))
			}
			s.files.EXPECT().Read(gomock.Any(), p).Return(tc.record, tc.recordErr)
			// Only a path that osapi does not manage is looked at as the
			// agent. A deployed path goes to the sum step, which reads as root.
			if (tc.recordErr == nil && tc.record.Undeployed) ||
				errors.Is(tc.recordErr, managedfile.ErrNotManaged) {
				s.files.EXPECT().
					Exists(gomock.Any(), p).
					Return(tc.onDisk != "" || tc.dir, nil)
			}
			var vfs avfs.VFS = fs
			if tc.noRead {
				// A read of the file fails the test: the sum step reads as
				// root, so a path that osapi did not deploy is never read.
				broken := failfs.New(fs)
				s.Require().NoError(broken.SetFailFunc(
					func(_ avfs.VFSBase, f avfs.FnVFS, _ *failfs.FailParam) error {
						if f == avfs.FnOpenFile || f == avfs.FnReadFile || f == avfs.FnLstat ||
							f == avfs.FnStat {
							return errors.New("read as root")
						}

						return nil
					},
				))
				vfs = broken
			}
			got, err := file.NewLinux(s.objects, s.files, vfs, nil, nil).
				Status(context.Background(), p)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantState, got.State)
			if tc.wantState == file.Unmanaged {
				s.Empty(got.SHA256)
			}
			if tc.path != "" {
				s.Equal(tc.wantSHA, got.SHA256)
			}
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}
