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

package cluster_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster/mocks"
)

// specYAML is a spec that obeys each rule.
const specYAML = `
url: https://ops.example.com
version: 0.3.0
hosts:
  - address: 192.0.2.10
    machine_id: eccbc87e4b5ce2fe28308fd9f2a7baf3
    roles: [nats, controller, agent]
`

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	store *mocks.MockStore
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.store = mocks.NewMockStore(s.ctrl)
}

// deps are the deps of the group, with the store, or with none.
func (s *MethodsPublicTestSuite) deps(
	none bool,
) cluster.Deps {
	if none {
		return cluster.Deps{}
	}

	return cluster.Deps{Store: s.store}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		none         bool
		setup        func()
		validateFunc func(cluster.Detail, error)
	}{
		{
			name: "when the store has the spec, it is the spec and its revision",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).
					Return(clusterspec.Spec{Version: "0.3.0"}, uint64(3), nil)
			},
			validateFunc: func(d cluster.Detail, err error) {
				s.Require().NoError(err)
				s.Equal(3, d.Revision)
				s.Equal("0.3.0", d.Spec.Version)
			},
		},
		{
			name: "when the store fails, it is the error",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).
					Return(clusterspec.Spec{}, uint64(0), clusterspec.ErrNotFound)
			},
			validateFunc: func(_ cluster.Detail, err error) {
				s.ErrorIs(err, clusterspec.ErrNotFound)
			},
		},
		{
			name:  "when the controller has no bucket for the spec, it is ErrOff",
			none:  true,
			setup: func() {},
			validateFunc: func(_ cluster.Detail, err error) {
				s.ErrorIs(err, cluster.ErrOff)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			tc.validateFunc(cluster.Get(context.Background(), s.deps(tc.none), cluster.GetInput{}))
		})
	}
}

func (s *MethodsPublicTestSuite) TestUpdate() {
	tests := []struct {
		name         string
		none         bool
		in           cluster.UpdateInput
		setup        func()
		validateFunc func(cluster.UpdateResult, error)
	}{
		{
			name: "when the spec obeys each rule, it is written on the revision that was read",
			in:   cluster.UpdateInput{Revision: 3, File: []byte(specYAML)},
			setup: func() {
				s.store.EXPECT().Put(gomock.Any(), gomock.Any(), uint64(3)).
					DoAndReturn(func(_ context.Context, sp clusterspec.Spec, _ uint64) (uint64, error) {
						s.Equal("https://ops.example.com", sp.URL)
						return 4, nil
					})
			},
			validateFunc: func(r cluster.UpdateResult, err error) {
				s.Require().NoError(err)
				s.Equal(4, r.Revision)
			},
		},
		{
			name:  "when the spec breaks a rule, it is invalid, and nothing is written",
			in:    cluster.UpdateInput{File: []byte("url: [")},
			setup: func() {},
			validateFunc: func(_ cluster.UpdateResult, err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
			},
		},
		{
			name: "when the spec changed after the read, it is ErrConflict",
			in:   cluster.UpdateInput{Revision: 3, File: []byte(specYAML)},
			setup: func() {
				s.store.EXPECT().Put(gomock.Any(), gomock.Any(), uint64(3)).
					Return(uint64(0), errors.Join(clusterspec.ErrConflict))
			},
			validateFunc: func(_ cluster.UpdateResult, err error) {
				s.ErrorIs(err, clusterspec.ErrConflict)
			},
		},
		{
			name:  "when the controller has no bucket for the spec, it is ErrOff",
			none:  true,
			in:    cluster.UpdateInput{File: []byte(specYAML)},
			setup: func() {},
			validateFunc: func(_ cluster.UpdateResult, err error) {
				s.ErrorIs(err, cluster.ErrOff)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			tc.validateFunc(cluster.Update(context.Background(), s.deps(tc.none), tc.in))
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
