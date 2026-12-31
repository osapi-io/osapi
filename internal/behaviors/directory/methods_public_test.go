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

package directory_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/directory"
	"github.com/osapi-io/osapi/internal/behaviors/directory/mocks"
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

func (s *MethodsPublicTestSuite) TestGet() {
	const p = "/var/lib/app"
	tests := []struct {
		name  string
		entry directory.Entry
		err   error
	}{
		{
			name:  "when the provider reads the directory",
			entry: directory.Entry{Path: p, Exists: true, Mode: "2750"},
		},
		{
			name: "when the provider fails",
			err:  errors.New("permission denied"),
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.mock.EXPECT().Get(gomock.Any(), p).Return(tc.entry, tc.err)

			got, err := directory.Get(context.Background(), s.mock, directory.GetInput{Path: p})

			if tc.err != nil {
				s.ErrorIs(err, tc.err)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.entry, got)
		})
	}
}

func (s *MethodsPublicTestSuite) TestUpdate() {
	const p = "/var/lib/app"
	tests := []struct {
		name    string
		in      directory.UpdateInput
		wantDir directory.Dir
		changed bool
		err     error
		wantErr string
		want    directory.Result
	}{
		{
			name:    "when the provider makes the directory with the setgid bit",
			in:      directory.UpdateInput{Path: p, Mode: "2770", Owner: "app", Group: "app"},
			wantDir: directory.Dir{Path: p, Mode: 0o2770, Owner: "app", Group: "app"},
			changed: true,
			want:    directory.Result{Path: p, Changed: true},
		},
		{
			name:    "when the directory is as asked",
			in:      directory.UpdateInput{Path: p, Mode: "755"},
			wantDir: directory.Dir{Path: p, Mode: 0o755},
			want:    directory.Result{Path: p},
		},
		{
			name:    "when the provider fails",
			in:      directory.UpdateInput{Path: p, Mode: "0755"},
			wantDir: directory.Dir{Path: p, Mode: 0o755},
			err:     errors.New("permission denied"),
		},
		{
			name:    "when the mode is not octal",
			in:      directory.UpdateInput{Path: p, Mode: "9"},
			wantErr: "the mode 9",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.wantErr == "" {
				s.mock.EXPECT().Set(gomock.Any(), tc.wantDir).Return(tc.changed, tc.err)
			}

			got, err := directory.Update(context.Background(), s.mock, tc.in)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			if tc.err != nil {
				s.ErrorIs(err, tc.err)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *MethodsPublicTestSuite) TestDelete() {
	const p = "/var/lib/app"
	tests := []struct {
		name      string
		recursive bool
		changed   bool
		err       error
		want      directory.Result
	}{
		{
			name:      "when the provider removes the directory and what it holds",
			recursive: true,
			changed:   true,
			want:      directory.Result{Path: p, Changed: true},
		},
		{
			name: "when there is no directory",
			want: directory.Result{Path: p},
		},
		{
			name: "when the provider fails",
			err:  errors.New("permission denied"),
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.mock.EXPECT().Remove(gomock.Any(), p, tc.recursive).Return(tc.changed, tc.err)

			got, err := directory.Delete(
				context.Background(),
				s.mock,
				directory.DeleteInput{Path: p, Recursive: tc.recursive},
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

// TestPaths: a request may not name a path of osapi or of the system, and may
// name a directory of an application below one.
func (s *MethodsPublicTestSuite) TestPaths() {
	tests := []struct {
		name   string
		method string
		path   string
		want   string
	}{
		{
			name: "when update names a path of osapi", method: "update",
			path: "/etc/osapi/privileged", want: "rule not_osapi_path",
		},
		{
			name: "when update names the root", method: "update",
			path: "/", want: "rule not_system_dir",
		},
		{
			name: "when update names a directory of the system", method: "update",
			path: "/run", want: "rule not_system_dir",
		},
		{
			name: "when update names the programs of the system", method: "update",
			path: "/usr/bin", want: "rule not_system_dir",
		},
		{
			name: "when update names the programs of root", method: "update",
			path: "/usr/sbin", want: "rule not_system_dir",
		},
		{
			name: "when update names the 64-bit libraries", method: "update",
			path: "/usr/lib64", want: "rule not_system_dir",
		},
		{
			name: "when update names the directory of the binary of osapi", method: "update",
			path: "/usr/local/bin", want: "rule not_system_dir",
		},
		{
			name: "when update names a directory below one of the system", method: "update",
			path: "/etc/app",
		},
		{
			name: "when update names a directory beside the binary of osapi", method: "update",
			path: "/usr/local/share/app",
		},
		{
			name: "when delete names the state of osapi", method: "delete",
			path: "/var/lib/osapi/agent", want: "rule not_osapi_path",
		},
		{
			name: "when delete names a directory of the system", method: "delete",
			path: "/var/lib", want: "rule not_system_dir",
		},
		{
			name: "when delete names the drop-ins of a unit", method: "delete",
			path: "/etc/systemd/system/app.service.d", want: "rule not_system_tree",
		},
		{
			name: "when delete names the configs of netplan", method: "delete",
			path: "/etc/netplan", want: "rule not_system_tree",
		},
		{
			name: "when delete names a directory of NetworkManager", method: "delete",
			path: "/etc/NetworkManager/conf.d", want: "rule not_system_tree",
		},
		{
			name: "when delete names a directory of an application", method: "delete",
			path: "/etc/app",
		},
		{
			name: "when delete names a directory beside a tree", method: "delete",
			path: "/etc/netplan-app",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := behavior.Lookup(directory.Behavior.Name()).Method(tc.method).Check(
				context.Background(), []byte(`{"path":"`+tc.path+`","mode":"0700"}`))

			if tc.want == "" {
				s.NoError(err)

				return
			}
			s.ErrorContains(err, tc.want)
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
