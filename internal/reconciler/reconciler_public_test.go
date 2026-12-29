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
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ReconcilerPublicTestSuite struct {
	suite.Suite
}

// deps is the deps of the reconcilers of the tests.
type deps struct {
	Name string
}

// handle is a handler that answers with the name of its deps.
func handle(
	_ context.Context,
	d deps,
	r reconciler.Request,
) (reconciler.Result, error) {
	if d.Name == "" {
		return reconciler.Result{}, errors.New("no deps")
	}

	return reconciler.Result{RequeueAfter: time.Duration(len(r.Key)) * time.Second}, nil
}

func (s *ReconcilerPublicTestSuite) TestDefine() {
	tests := []struct {
		name         string
		opts         []reconciler.Option
		validateFunc func(d *reconciler.Definition)
	}{
		{
			name: "when it has no option, the keys of its process give its workers and its resync",
			validateFunc: func(d *reconciler.Definition) {
				s.Equal("web", d.Name)
				s.Equal("Does a thing.", d.Does)
				s.Equal(reconciler.ModeLeader, d.Mode)
				s.Zero(d.Workers)
				s.Zero(d.Resync)
				s.False(d.OwnResync)
				s.Empty(d.Sources)
			},
		},
		{
			name: "when it has each option, the definition has each one",
			opts: []reconciler.Option{
				reconciler.Kind("Web"),
				reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
				reconciler.Every(time.Minute),
				reconciler.Resync(time.Hour),
				reconciler.Each(),
				reconciler.Workers(4),
				reconciler.Allows(types.Permission("hostname:write")),
			},
			validateFunc: func(d *reconciler.Definition) {
				s.Equal("Web", d.Kind)
				s.Equal([]reconciler.Source{
					{Bucket: reconciler.BucketRegistry, Pattern: "agents.>"},
					{Every: time.Minute},
				}, d.Sources)
				s.Equal(time.Hour, d.Resync)
				s.True(d.OwnResync)
				s.Equal(reconciler.ModeEach, d.Mode)
				s.Equal(4, d.Workers)
				s.Equal([]types.Permission{"hostname:write"}, d.Allows)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := reconciler.Define("web", "Does a thing.", handle, tc.opts...)

			tc.validateFunc(d)
		})
	}
}

func (s *ReconcilerPublicTestSuite) TestPrincipal() {
	tests := []struct {
		name string
		def  string
		want string
	}{
		{
			name: "when the reconciler is hostname, it is reconciler:hostname",
			def:  "hostname",
			want: "reconciler:hostname",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := reconciler.Define(tc.def, "Does a thing.", handle)

			s.Equal(tc.want, d.Principal())
		})
	}
}

func (s *ReconcilerPublicTestSuite) TestProvide() {
	tests := []struct {
		name    string
		provide func(d *reconciler.Definition) error
		wantErr error
	}{
		{
			name: "when the deps have the type of the handler, it is nil",
			provide: func(d *reconciler.Definition) error {
				return reconciler.Provide(d, func() deps { return deps{Name: "a"} })
			},
		},
		{
			name: "when the deps have another type, it is ErrDeps",
			provide: func(d *reconciler.Definition) error {
				return reconciler.Provide(d, func() string { return "a" })
			},
			wantErr: reconciler.ErrDeps,
		},
		{
			name: "when the definition is nil, such as a name that nothing registered, it is ErrNoReconciler",
			provide: func(*reconciler.Definition) error {
				return reconciler.Provide(
					reconciler.Lookup("nosuch"),
					func() deps { return deps{} },
				)
			},
			wantErr: reconciler.ErrNoReconciler,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := reconciler.Define("web", "Does a thing.", handle)

			err := tc.provide(d)

			s.ErrorIs(err, tc.wantErr)
		})
	}
}

func (s *ReconcilerPublicTestSuite) TestProvided() {
	tests := []struct {
		name         string
		provide      bool
		validateFunc func(got any)
	}{
		{
			name:    "when Provide gave deps, it is them",
			provide: true,
			validateFunc: func(got any) {
				s.Equal(deps{Name: "a"}, got)
			},
		},
		{
			name: "when Provide gave none, it is nil",
			validateFunc: func(got any) {
				s.Nil(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := reconciler.Define("web", "Does a thing.", handle)
			if tc.provide {
				s.Require().NoError(reconciler.Provide(d, func() deps { return deps{Name: "a"} }))
			}

			tc.validateFunc(d.Provided())
		})
	}
}

func TestReconcilerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilerPublicTestSuite))
}
