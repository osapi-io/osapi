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

package certificate_test

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/certificate"
	"github.com/osapi-io/osapi/internal/provider/localstate"
	providermocks "github.com/osapi-io/osapi/internal/provider/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	managedfilemocks "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	objectmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object/mocks"
)

const (
	caPath = "/usr/local/share/ca-certificates/osapi-internal-ca.crt"
	caPEM  = "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n"
)

// WriterPublicTestSuite covers what no example can: update-ca-certificates
// failing, which a fake host's commands do not do.
type WriterPublicTestSuite struct {
	suite.Suite

	files   *managedfilemocks.MockProvider
	objects *objectmocks.MockProvider
	exec    *hostmocks.MockExec
	esc     *hostmocks.MockEscalator
	fs      avfs.VFS
}

func (s *WriterPublicTestSuite) SetupSubTest() {
	ctrl := gomock.NewController(s.T())
	s.files = managedfilemocks.NewMockProvider(ctrl)
	// Whether a file is at a path changes no answer that these callers read:
	// they read only whether osapi deployed it.
	s.files.EXPECT().Exists(gomock.Any(), gomock.Any()).Return(true, nil).AnyTimes()
	s.objects = objectmocks.NewMockProvider(ctrl)
	s.exec = hostmocks.NewMockExec(ctrl)
	s.esc = hostmocks.NewMockEscalator(ctrl)
	s.fs = memfs.New()
	s.Require().NoError(s.fs.MkdirAll("/usr/local/share/ca-certificates", 0o755))
}

func (s *WriterPublicTestSuite) writer() certificate.Provider {
	p, err := certificate.NewWriter(behavior.Host{
		Platform:  behavior.PlatformDebian,
		FS:        s.fs,
		Exec:      s.exec,
		Escalator: s.esc,
		Required: map[string]any{
			managedfile.Behavior.Name(): s.files,
			object.Behavior.Name():      s.objects,
		},
	})
	s.Require().NoError(err)

	return p
}

// marked matches a write of the CA whose record carries the mark of a
// rebuild that did not finish, beside the object it came from.
func marked() gomock.Matcher {
	return gomock.Cond(func(f managedfile.File) bool {
		return f.Path == caPath && string(f.Content) == caPEM &&
			f.Object == "internal-ca.pem" && f.ObjectSHA256 == "abc" &&
			maps.Equal(f.Metadata, map[string]string{
				"object": "internal-ca.pem", managedfile.Unapplied: "true",
			})
	})
}

// TestNoObjectStore: an agent with file state and no object store reads only.
// A deploy is unsupported, not a call on a nil object provider, which
// panicked.
func (s *WriterPublicTestSuite) TestNoObjectStore() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a deploy is unsupported",
			validateFunc: func() {
				p, err := certificate.NewWriter(behavior.Host{
					Platform:  behavior.PlatformDebian,
					FS:        s.fs,
					Exec:      s.exec,
					Escalator: s.esc,
					Required:  map[string]any{managedfile.Behavior.Name(): s.files},
				})
				s.Require().NoError(err)

				s.NotPanics(func() {
					_, err = certificate.Create(context.Background(), p,
						certificate.CreateInput{Name: "internal-ca", Object: "internal-ca.pem"})
				})
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestRetryAfterAFailedDeploy: a CA whose file landed and whose rebuild of
// the trust store failed is rebuilt by a retry with the same input. The
// record of the file is marked, so the retry's write changes; managedfile's
// own test shows that a marked record makes a write of the same content
// change. A call after a rebuild that worked changes nothing.
func (s *WriterPublicTestSuite) TestRetryAfterAFailedDeploy() {
	tests := []struct {
		name        string
		written     bool
		rebuild     error
		markErr     error
		wantChanged bool
		wantError   string
	}{
		{
			name:      "when the rebuild fails, the record is marked",
			written:   true,
			rebuild:   errors.New("cannot link"),
			wantError: "update-ca-certificates: cannot link",
		},
		{
			name:      "when the rebuild fails and the record cannot be marked, it is both errors",
			written:   true,
			rebuild:   errors.New("cannot link"),
			markErr:   errors.New("store down"),
			wantError: "update-ca-certificates: cannot link\nstore down",
		},
		{
			name:        "when the retry's write changes the marked record, it rebuilds",
			written:     true,
			wantChanged: true,
		},
		{
			name: "when the trust store was rebuilt, it changes nothing",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.files.EXPECT().Read(gomock.Any(), caPath).Return(managedfile.Record{
				Path: caPath, Metadata: map[string]string{"object": "internal-ca.pem"},
			}, nil)
			s.objects.EXPECT().Object(gomock.Any(), "internal-ca.pem").
				Return(object.Object{Content: caPEM, SHA256: "abc"}, nil)
			s.files.EXPECT().Write(gomock.Any(), gomock.Cond(func(f managedfile.File) bool {
				return f.Metadata[managedfile.Unapplied] == ""
			})).Return(tc.written, nil)
			if tc.written {
				s.esc.EXPECT().
					Escalate(gomock.Any(), "certificate", "update", gomock.Any()).
					Return([]byte("{}"), tc.rebuild)
			}
			if tc.rebuild != nil {
				s.files.EXPECT().Write(gomock.Any(), marked()).Return(true, tc.markErr)
			}

			changed, err := s.writer().Deploy(
				context.Background(), "internal-ca", "internal-ca.pem", false)

			s.Equal(tc.wantChanged, changed)
			if tc.wantError != "" {
				s.EqualError(err, tc.wantError)

				return
			}
			s.NoError(err)
		})
	}
}

// TestRetryAfterAFailedRemove: when the rebuild fails after a remove, the
// file is put back with its record marked, so a retry removes it and
// rebuilds again. Without the file, nothing can be put back.
func (s *WriterPublicTestSuite) TestRetryAfterAFailedRemove() {
	tests := []struct {
		name      string
		onDisk    bool
		markErr   error
		wantError string
	}{
		{
			name:      "when the file is there, it is put back",
			onDisk:    true,
			wantError: "update-ca-certificates: cannot link, so " + caPath + " was put back",
		},
		{
			name:      "when the file is there and cannot be put back, it is both errors",
			onDisk:    true,
			markErr:   errors.New("store down"),
			wantError: "update-ca-certificates: cannot link\nstore down",
		},
		{
			name:      "when the file cannot be read, it is not put back",
			wantError: "update-ca-certificates: cannot link",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.onDisk {
				s.Require().NoError(s.fs.WriteFile(caPath, []byte(caPEM), 0o644))
			}
			s.files.EXPECT().Read(gomock.Any(), caPath).Return(managedfile.Record{
				Path: caPath, Metadata: map[string]string{"object": "internal-ca.pem"},
				ObjectSHA256: "abc",
			}, nil)
			s.files.EXPECT().Remove(gomock.Any(), caPath).Return(true, nil)
			s.esc.EXPECT().Escalate(
				gomock.Any(), "certificate", "update",
				certificate.UpdateStepInput{Fresh: true},
			).Return(nil, errors.New("cannot link"))
			if tc.onDisk {
				s.files.EXPECT().Write(gomock.Any(), marked()).Return(true, tc.markErr)
			}

			changed, err := s.writer().Remove(context.Background(), "internal-ca")

			s.False(changed)
			s.EqualError(err, tc.wantError)
		})
	}
}

// TestRetryAfterAFailedRecord: managedfile writes the record of a new CA
// before its file, so a create whose last record failed leaves a record that
// the retry accepts as osapi's own. The retry records the CA and rebuilds
// the trust store, and does not refuse the file.
func (s *WriterPublicTestSuite) TestRetryAfterAFailedRecord() {
	tests := []struct {
		name         string
		validateFunc func(first error, changed bool, retry error)
	}{
		{
			name: "when the record after the CA file fails, a retry deploys it",
			validateFunc: func(first error, changed bool, retry error) {
				s.ErrorContains(first, "update state: store down")
				s.Require().NoError(retry)
				s.True(changed)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			local := localstate.New(s.fs, "/var/lib/osapi/state")
			state := providermocks.NewMockFileState(gomock.NewController(s.T()))
			failed := false
			state.EXPECT().KVGet(gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(local.KVGet).AnyTimes()
			state.EXPECT().KVPut(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(ctx context.Context, b, k string, v []byte) (uint64, error) {
					// The record after the file fails one time.
					if !failed && !strings.Contains(string(v), managedfile.Unapplied) {
						failed = true

						return 0, errors.New("store down")
					}

					return local.KVPut(ctx, b, k, v)
				}).AnyTimes()
			// Root writes the CA file, as the write step of managedfile does.
			s.esc.EXPECT().Escalate(gomock.Any(), "certificate", "write", gomock.Any()).
				DoAndReturn(func(_ context.Context, _, _ string, in any) ([]byte, error) {
					w := in.(managedfile.WriteInput)
					//nolint:errcheck // a file that is not there yet reads as empty
					old, _ := s.fs.ReadFile(w.Path)
					if string(old) == string(w.Content) {
						return []byte(`{"changed":false}`), nil
					}

					return []byte(`{"changed":true}`), s.fs.WriteFile(w.Path, w.Content, 0o644)
				}).Times(2)
			s.esc.EXPECT().Escalate(gomock.Any(), "certificate", "update", gomock.Any()).
				Return([]byte("{}"), nil)
			s.objects.EXPECT().Object(gomock.Any(), "internal-ca.pem").
				Return(object.Object{Content: caPEM, SHA256: "abc"}, nil).
				Times(2)
			h := behavior.Host{
				Platform:        behavior.PlatformDebian,
				FS:              s.fs,
				Exec:            s.exec,
				Escalator:       s.esc,
				FileState:       state,
				FileStateBucket: "file-state",
				Hostname:        func() string { return "web-01" },
			}
			files, err := behavior.Build(managedfile.Behavior, h)
			s.Require().NoError(err)
			h.Required = map[string]any{
				managedfile.Behavior.Name(): files,
				object.Behavior.Name():      s.objects,
			}
			p, err := certificate.NewWriter(h)
			s.Require().NoError(err)

			_, first := p.Deploy(context.Background(), "internal-ca", "internal-ca.pem", true)
			changed, retry := p.Deploy(context.Background(), "internal-ca", "internal-ca.pem", true)

			tc.validateFunc(first, changed, retry)
		})
	}
}

func TestWriterPublicTestSuite(t *testing.T) {
	suite.Run(t, new(WriterPublicTestSuite))
}
