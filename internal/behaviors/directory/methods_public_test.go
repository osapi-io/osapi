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
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.mock.EXPECT().Set(gomock.Any(), tc.wantDir).Return(tc.changed, tc.err)

			got, err := directory.Update(context.Background(), s.mock, tc.in)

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

func TestMethodsPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
