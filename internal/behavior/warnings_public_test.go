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

package behavior_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/osapi-io/gohai/pkg/gohai/collector"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
)

type WarningsPublicTestSuite struct {
	suite.Suite
}

func TestWarningsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(WarningsPublicTestSuite))
}

func (s *WarningsPublicTestSuite) TestWarnings() {
	a, b := errors.New("read /etc/shadow: permission denied"), errors.New("getent failed")
	tests := []struct {
		name string
		err  error
		want []string
	}{
		{name: "when there is no error", err: nil},
		{name: "when the error is one", err: a, want: []string{a.Error()}},
		{
			name: "when the errors are joined, in a wrapped join",
			err:  fmt.Errorf("users: %w", errors.Join(a, errors.Join(b))),
			want: []string{"users: read /etc/shadow: permission denied", "getent failed"},
		},
		{
			name: "when the joins nest",
			err:  errors.Join(a, errors.Join(b, nil)),
			want: []string{a.Error(), b.Error()},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.Warnings(tc.err))
		})
	}
}

func (s *WarningsPublicTestSuite) TestPartial() {
	tests := []struct {
		name    string
		err     error
		wantErr string
	}{
		{name: "when there is no error"},
		{
			name:    "when the error joins parts",
			err:     errors.Join(errors.New("a"), errors.New("b")),
			wantErr: "a\nb",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := behavior.Partial(tc.err)
			if tc.wantErr == "" {
				s.NoError(err)

				return
			}
			s.EqualError(err, tc.wantErr)
		})
	}
}

func (s *WarningsPublicTestSuite) TestSplit() {
	other := errors.New("no fact")
	tests := []struct {
		name         string
		err          error
		wantWarnings []string
		wantRest     error
	}{
		{
			name: "when a wrapped error is partial, its parts are warnings",
			err: fmt.Errorf(
				"read: %w",
				behavior.Partial(errors.Join(errors.New("a"), errors.New("b"))),
			),
			wantWarnings: []string{"a", "b"},
		},
		{name: "when the error is not partial, it stays an error", err: other, wantRest: other},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			warnings, rest := behavior.Split(tc.err)
			s.Equal(tc.wantWarnings, warnings)
			s.Equal(tc.wantRest, rest)
		})
	}
}

func (s *WarningsPublicTestSuite) TestPrivilegeWarning() {
	tests := []struct {
		name string
		p    collector.Privilege
		want []string
	}{
		{name: "when the read needs no privilege", p: collector.NoPrivilege()},
		{name: "when the privilege is empty"},
		{
			name: "when the read needs root",
			p:    collector.NeedsPrivilege("/etc/shadow", "locked is unset", collector.StatusOK),
			want: []string{"the agent does not run as root, so locked is unset"},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.PrivilegeWarning(tc.p))
		})
	}
}
