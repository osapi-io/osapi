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

package reconciler_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/reconciler"
)

type RegistryPublicTestSuite struct {
	suite.Suite
}

func (s *RegistryPublicTestSuite) TearDownSubTest() {
	reconciler.Unregister("registrytest")
}

func (s *RegistryPublicTestSuite) TestEnded() {
	tests := []struct {
		name string
		err  error
	}{
		{name: "when an error ends, it is ErrEnded and the error", err: errors.New("boom")},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := reconciler.Ended(tc.err)

			s.ErrorIs(got, reconciler.ErrEnded)
			s.ErrorIs(got, tc.err)
		})
	}
}

func (s *RegistryPublicTestSuite) TestRegister() {
	tests := []struct {
		name          string
		twice         bool
		wantDuplicate bool
	}{
		{name: "when a name registers one time, it is not a duplicate"},
		{
			name:          "when two definitions have the name, validate reports it",
			twice:         true,
			wantDuplicate: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := reconciler.Register(reconciler.Define("registrytest", "Does a thing.", handle))
			if tc.twice {
				d = reconciler.Register(reconciler.Define("registrytest", "Does a thing.", handle))
			}

			s.Same(d, reconciler.Lookup("registrytest"))
			rules := make([]string, 0, 1)
			for _, p := range reconciler.Validate(d) {
				rules = append(rules, p.Rule)
			}
			s.Equal(tc.wantDuplicate, slices.Contains(rules, reconciler.RuleDuplicate))
		})
	}
}

func (s *RegistryPublicTestSuite) TestAll() {
	tests := []struct {
		name string
		want []string
	}{
		{
			name: "when two are registered, they are in name order",
			want: []string{"hostname", "registrytest"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			reconciler.Register(reconciler.Define("registrytest", "Does a thing.", handle))
			reconciler.Register(reconciler.Define("hostname", "Does a thing.", handle))
			defer reconciler.Unregister("hostname")

			got := make([]string, 0, len(tc.want))
			for _, d := range reconciler.All() {
				got = append(got, d.Name)
			}

			s.Equal(tc.want, got)
		})
	}
}

func (s *RegistryPublicTestSuite) TestLookup() {
	tests := []struct {
		name    string
		lookup  string
		wantNil bool
	}{
		{name: "when the name is registered, it is the definition", lookup: "registrytest"},
		{name: "when the name is not registered, it is nil", lookup: "nosuch", wantNil: true},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			reconciler.Register(reconciler.Define("registrytest", "Does a thing.", handle))

			got := reconciler.Lookup(tc.lookup)

			s.Equal(tc.wantNil, got == nil)
		})
	}
}

func TestRegistryPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RegistryPublicTestSuite))
}
