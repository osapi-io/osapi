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

package wiring_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/wiring"
)

type WiringPublicTestSuite struct {
	suite.Suite
}

func TestWiringPublicTestSuite(t *testing.T) {
	suite.Run(t, new(WiringPublicTestSuite))
}

func (s *WiringPublicTestSuite) TestTake() {
	tests := []struct {
		name    string
		reports []error
		want    []string
	}{
		{name: "when nothing is reported it is nil"},
		{
			name:    "when two are reported it joins both",
			reports: []error{errors.New("one"), errors.New("two")},
			want:    []string{"one", "two"},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			//nolint:errcheck // it clears the errors of an earlier row
			_ = wiring.Take()
			for _, err := range tt.reports {
				wiring.Report(err)
			}
			err := wiring.Take()
			if len(tt.want) == 0 {
				s.NoError(err)
				return
			}
			for _, w := range tt.want {
				s.ErrorContains(err, w)
			}
			s.NoError(wiring.Take(), "Take clears what it returned")
		})
	}
}

func (s *WiringPublicTestSuite) TestCheck() {
	// found is what the check finds. The check stays, so the other tests of
	// the package see it, and it finds nothing after this test.
	var found error
	wiring.Check(func() error { return found })
	defer func() { found = nil }()
	tests := []struct {
		name         string
		found        error
		validateFunc func(err error)
	}{
		{
			name: "when the check finds nothing, nil",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:  "when the check finds a mistake, each Take returns it",
			found: errors.New("acme.a requires acme.b"),
			validateFunc: func(err error) {
				s.ErrorContains(err, "acme.a requires acme.b")
				s.ErrorContains(wiring.Take(), "acme.a requires acme.b")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			found = tt.found
			tt.validateFunc(wiring.Take())
		})
	}
}

// register stands in for a Register that keeps the package of its caller.
func register() string {
	return wiring.Caller()
}

func (s *WiringPublicTestSuite) TestCaller() {
	tests := []struct {
		name string
		want string
	}{
		{
			name: "when a registry asks, it is the package that called the registry",
			want: "github.com/osapi-io/osapi/internal/wiring_test",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, register())
		})
	}
}

func (s *WiringPublicTestSuite) TestDuplicate() {
	tests := []struct {
		name string
		want string
	}{
		{
			name: "when a name is registered twice, the error names the two packages",
			want: `behavior "sysctl" is registered by example.com/a and again by example.com/b: rename one of them`,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			//nolint:errcheck // it clears the errors of an earlier test
			_ = wiring.Take()
			wiring.Duplicate("behavior", "sysctl", "example.com/a", "example.com/b")
			s.EqualError(wiring.Take(), tt.want)
		})
	}
}
