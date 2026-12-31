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
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile/mocks"
)

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	mock *mocks.MockProvider
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.mock = mocks.NewMockProvider(s.ctrl)
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func (s *MethodsPublicTestSuite) TestUpdate() {
	meta := map[string]string{"owner": "sysctl"}
	tests := []struct {
		name     string
		in       managedfile.UpdateInput
		wantFile *managedfile.File
		changed  bool
		err      error
		want     managedfile.Result
		wantErr  string
	}{
		{
			name: "when the provider writes the file",
			in: managedfile.UpdateInput{
				Path:     "/etc/motd",
				Content:  "hello\n",
				Metadata: meta,
			},
			wantFile: &managedfile.File{
				Path:     "/etc/motd",
				Content:  []byte("hello\n"),
				Metadata: meta,
			},
			changed: true,
			want:    managedfile.Result{Path: "/etc/motd", Changed: true},
		},
		{
			name: "when the content is in a staged file, the staged file reaches the provider",
			in: managedfile.UpdateInput{
				Path: "/opt/big.bin", Staged: "0123456789abcdef0123456789abcdef",
				Size: 4, SHA256: "sum",
			},
			wantFile: &managedfile.File{
				Path:    "/opt/big.bin",
				Content: []byte{},
				Staged: &managedfile.Staged{
					Name: "0123456789abcdef0123456789abcdef", Size: 4, SHA256: "sum",
				},
			},
			changed: true,
			want:    managedfile.Result{Path: "/opt/big.bin", Changed: true},
		},
		{
			name: "when a mode, owner and group are given, they reach the provider",
			in: managedfile.UpdateInput{
				Path: "/etc/myapp/token", Content: "s\n", Mode: "0600",
				Owner: "root", Group: "root", Secret: true,
			},
			wantFile: &managedfile.File{
				Path: "/etc/myapp/token", Content: []byte("s\n"), Mode: 0o600,
				Owner: "root", Group: "root", Secret: true,
			},
			want: managedfile.Result{Path: "/etc/myapp/token"},
		},
		{
			name:     "when the provider fails",
			in:       managedfile.UpdateInput{Path: "/etc/motd", Content: "hello\n"},
			wantFile: &managedfile.File{Path: "/etc/motd", Content: []byte("hello\n")},
			err:      errors.New("disk full"),
			wantErr:  "disk full",
		},
		{
			name:    "when the mode is not octal, nothing is written",
			in:      managedfile.UpdateInput{Path: "/etc/motd", Content: "x", Mode: "rw-------"},
			wantErr: "invalid mode",
		},
		{
			name:    "when the mode is out of range, nothing is written",
			in:      managedfile.UpdateInput{Path: "/etc/motd", Content: "x", Mode: "17777"},
			wantErr: "invalid mode",
		},
		{
			name: "when the owner is a machine account, it reaches the provider",
			in:   managedfile.UpdateInput{Path: "/etc/motd", Content: "x", Owner: "build$"},
			wantFile: &managedfile.File{
				Path: "/etc/motd", Content: []byte("x"), Owner: "build$",
			},
			want: managedfile.Result{Path: "/etc/motd"},
		},
		{
			name:    "when the group is not a group name, nothing is written",
			in:      managedfile.UpdateInput{Path: "/etc/motd", Content: "x", Group: "-g"},
			wantErr: "invalid owner or group",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.wantFile != nil {
				s.mock.EXPECT().Write(gomock.Any(), *tc.wantFile).Return(tc.changed, tc.err)
			}

			got, err := managedfile.Update(context.Background(), s.mock, tc.in)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *MethodsPublicTestSuite) TestDelete() {
	tests := []struct {
		name    string
		changed bool
		err     error
		want    managedfile.Result
	}{
		{
			name:    "when the provider removes the file",
			changed: true,
			want:    managedfile.Result{Path: "/etc/motd", Changed: true},
		},
		{
			name: "when there was no file to remove",
			want: managedfile.Result{Path: "/etc/motd"},
		},
		{
			name: "when the provider fails",
			err:  managedfile.ErrUnreadable,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.mock.EXPECT().Remove(gomock.Any(), "/etc/motd").Return(tc.changed, tc.err)

			got, err := managedfile.Delete(
				context.Background(),
				s.mock,
				managedfile.DeleteInput{Path: "/etc/motd"},
			)

			if tc.err != nil {
				s.ErrorIs(err, tc.err)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name   string
		record managedfile.Record
		err    error
	}{
		{
			name:   "when osapi keeps a record of the file",
			record: managedfile.Record{Path: "/etc/motd"},
		},
		{
			name: "when osapi does not manage the file",
			err:  managedfile.ErrNotManaged,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.mock.EXPECT().Read(gomock.Any(), "/etc/motd").Return(tc.record, tc.err)

			got, err := managedfile.Get(
				context.Background(),
				s.mock,
				managedfile.GetInput{Path: "/etc/motd"},
			)

			if tc.err != nil {
				s.ErrorIs(err, tc.err)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.record, got)
		})
	}
}

func (s *MethodsPublicTestSuite) TestStatus() {
	rec := managedfile.Record{Path: "/etc/motd", SHA256: "abc"}
	tests := []struct {
		name         string
		path         string
		record       managedfile.Record
		readErr      error
		exists       bool
		existsErr    error
		noExists     bool
		validateFunc func(managedfile.StatusResult, error)
	}{
		{
			// A deployed file can be one that only root reads, under a
			// directory that the agent cannot search, so the caller reads it
			// as root.
			name:     "when osapi deployed the file, it is managed and the path is not looked at",
			record:   rec,
			noExists: true,
			validateFunc: func(got managedfile.StatusResult, err error) {
				s.Require().NoError(err)
				s.Equal(managedfile.StatusResult{
					State: managedfile.StateManaged, Deployed: true, Record: rec,
				}, got)
			},
		},
		{
			name:    "when osapi keeps no record and a file is there, it is unmanaged",
			readErr: managedfile.ErrNotManaged,
			exists:  true,
			validateFunc: func(got managedfile.StatusResult, err error) {
				s.Require().NoError(err)
				s.Equal(managedfile.StatusResult{
					State:  managedfile.StateUnmanaged,
					Record: managedfile.Record{Path: "/etc/motd"},
				}, got)
			},
		},
		{
			name:    "when osapi keeps no record and nothing is there, it is missing",
			readErr: managedfile.ErrNotManaged,
			validateFunc: func(got managedfile.StatusResult, err error) {
				s.Require().NoError(err)
				s.Equal(managedfile.StatusResult{
					State:  managedfile.StateMissing,
					Record: managedfile.Record{Path: "/etc/motd"},
				}, got)
			},
		},
		{
			name:   "when osapi stopped managing a file that is there, it is unmanaged",
			record: managedfile.Record{Path: "/etc/motd", Undeployed: true},
			exists: true,
			validateFunc: func(got managedfile.StatusResult, err error) {
				s.Require().NoError(err)
				s.Equal(managedfile.StatusResult{
					State:  managedfile.StateUnmanaged,
					Record: managedfile.Record{Path: "/etc/motd", Undeployed: true},
				}, got)
			},
		},
		{
			name:     "when the record cannot be read, it fails",
			readErr:  managedfile.ErrUnreadable,
			noExists: true,
			validateFunc: func(_ managedfile.StatusResult, err error) {
				s.ErrorContains(err, "record unreadable")
			},
		},
		{
			name:      "when a path that osapi does not manage cannot be looked at, it fails",
			readErr:   managedfile.ErrNotManaged,
			existsErr: errors.New("permission denied"),
			validateFunc: func(_ managedfile.StatusResult, err error) {
				s.ErrorContains(err, "permission denied")
			},
		},
		{
			name:     "when the path is relative, it fails",
			path:     "etc/motd",
			noExists: true,
			validateFunc: func(_ managedfile.StatusResult, err error) {
				s.ErrorContains(err, "want an absolute path")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			path := "/etc/motd"
			if tc.path != "" {
				path = tc.path
			} else {
				s.mock.EXPECT().Read(gomock.Any(), path).Return(tc.record, tc.readErr)
			}
			if !tc.noExists {
				s.mock.EXPECT().Exists(gomock.Any(), path).Return(tc.exists, tc.existsErr)
			}

			got, err := managedfile.Status(
				context.Background(),
				s.mock,
				managedfile.GetInput{Path: path},
			)

			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestMarkUnapplied() {
	tests := []struct {
		name     string
		metadata map[string]string
		want     map[string]string
	}{
		{
			name: "when the input has no metadata, it gets the mark",
			want: map[string]string{managedfile.Unapplied: "true"},
		},
		{
			name:     "when the input has metadata, the mark is added to a copy",
			metadata: map[string]string{"key": "a"},
			want:     map[string]string{"key": "a", managedfile.Unapplied: "true"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			in := managedfile.UpdateInput{Path: "/etc/motd", Content: "hi\n", Metadata: tc.metadata}

			got := managedfile.MarkUnapplied(in)

			s.Equal(tc.want, got.Metadata)
			s.Equal(in.Path, got.Path)
			s.Equal(in.Content, got.Content)
			s.NotContains(in.Metadata, managedfile.Unapplied)
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
