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
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/wiring"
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
	const pkg = "github.com/osapi-io/osapi/internal/reconciler_test"
	tests := []struct {
		name    string
		twice   bool
		wantErr string
	}{
		{name: "when a name registers one time, the start has no error"},
		{
			name:  "when two definitions have the name, the first stays and the start stops",
			twice: true,
			wantErr: `reconciler "registrytest" is registered by ` + pkg +
				" and again by " + pkg + ": rename one of them",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Require().NoError(wiring.Take())
			d := reconciler.Register(reconciler.Define("registrytest", "Does a thing.", handle))
			if tc.twice {
				reconciler.Register(reconciler.Define("registrytest", "Does a thing.", handle))
			}

			s.Same(d, reconciler.Lookup("registrytest"))
			err := wiring.Take()
			if tc.wantErr == "" {
				s.NoError(err)

				return
			}
			s.EqualError(err, tc.wantErr)
		})
	}
}

func (s *RegistryPublicTestSuite) TestRegisteredBy() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a package registers the reconciler, it is that package",
			validateFunc: func() {
				reconciler.Register(reconciler.Define("registeredby", "Does a thing.", handle))
				defer reconciler.Unregister("registeredby")
				s.Equal("github.com/osapi-io/osapi/internal/reconciler_test",
					reconciler.RegisteredBy("registeredby"))
			},
		},
		{
			name: "when no package registers the name, it is empty",
			validateFunc: func() {
				s.Empty(reconciler.RegisteredBy("registrynone"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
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

func (s *RegistryPublicTestSuite) TestUnregister() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a test removes its reconciler, a second run registers it again",
			validateFunc: func() {
				d := reconciler.Define("registrygone", "Does a thing.", handle)
				reconciler.Register(d)
				reconciler.Unregister("registrygone")
				s.Nil(reconciler.Lookup("registrygone"))
				reconciler.Register(d)
				s.Same(d, reconciler.Lookup("registrygone"))
				reconciler.Unregister("registrygone")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestRegistryPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RegistryPublicTestSuite))
}
