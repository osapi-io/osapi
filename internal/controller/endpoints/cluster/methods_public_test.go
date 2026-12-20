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
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/validation"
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

	ctrl       *gomock.Controller
	store      *mocks.MockStore
	components *mocks.MockComponents
	// request is the span of the request, and recorder has the spans under it.
	request  context.Context
	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
}

// opsID is the machine ID of the host of specYAML, which has NATS and the
// controller that answers.
const opsID = "eccbc87e4b5ce2fe28308fd9f2a7baf3"

// natsHost is the registration of the NATS server on the host of specYAML.
var natsHost = job.ComponentRegistration{Type: "nats", Hostname: "ops-01", MachineID: opsID}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.store = mocks.NewMockStore(s.ctrl)
	s.components = mocks.NewMockComponents(s.ctrl)
	s.previous, s.recorder = otel.GetTracerProvider(), tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	s.request, _ = otel.Tracer("test").Start(context.Background(), "request")
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// lookup checks that the read of what cluster_servers compares has a span under
// the one of the request, with status.
func (s *MethodsPublicTestSuite) lookup(
	status codes.Code,
) {
	s.Require().Len(s.recorder.Ended(), 1)
	sp := s.recorder.Ended()[0]
	s.Equal("validate.cluster_servers", sp.Name())
	s.Equal(trace.SpanContextFromContext(s.request).SpanID(), sp.Parent().SpanID())
	s.Equal(status, sp.Status().Code)
}

// registry makes the registry answer with the components rs, or with err.
func (s *MethodsPublicTestSuite) registry(
	err error,
	rs ...job.ComponentRegistration,
) {
	s.components.EXPECT().ListComponents(gomock.Any()).Return(rs, err)
}

// runs makes the registry and the store give what runs now: NATS on the host of
// specYAML, and no spec.
func (s *MethodsPublicTestSuite) runs() {
	s.registry(nil, job.ComponentRegistration{Type: "controller"}, natsHost)
	s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
}

// deps are the deps of the group, with the store, or with none.
func (s *MethodsPublicTestSuite) deps(
	none bool,
) cluster.Deps {
	if none {
		return cluster.Deps{}
	}

	return cluster.Deps{Store: s.store, Components: s.components, MachineID: opsID}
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
					Return(clusterspec.Spec{}, uint64(0), errors.New("no NATS"))
			},
			validateFunc: func(_ cluster.Detail, err error) {
				s.ErrorContains(err, "no NATS")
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
				s.Empty(s.recorder.Ended())
			},
		},
		{
			name:  "when the file is not a spec, it is invalid, and nothing is written",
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

			tc.validateFunc(cluster.Update(s.request, s.deps(tc.none), tc.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestRefuseServers() {
	// unread is the refusal of a spec whose servers the lookup cannot read.
	const unread = "hosts: the controller could not read the machines of NATS and of the " +
		"controller, or the spec that it has: try again (rule cluster_servers)"
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(error)
	}{
		{
			name:  "when NATS and the controller run on the hosts of the spec, it passes",
			setup: s.runs,
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.lookup(codes.Unset)
			},
		},
		{
			name: "when NATS runs on another machine, the spec is refused on hosts",
			setup: func() {
				s.registry(nil, job.ComponentRegistration{
					Type: "nats", MachineID: "d530664edc1c431eb5ef1e9dfd6617a5",
				})
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, "hosts: 192.0.2.10 has the role nats and the machine ID "+
					"eccbc87e4b5ce2fe28308fd9f2a7baf3, and nats runs on the machine "+
					"d530664edc1c431eb5ef1e9dfd6617a5")
				s.lookup(codes.Unset)
			},
		},
		{
			name: "when no NATS server of the registry has a machine ID, the spec is refused",
			setup: func() {
				s.registry(nil, job.ComponentRegistration{Type: "controller", MachineID: "x"},
					job.ComponentRegistration{Type: "nats"})
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, unread)
				s.lookup(codes.Error)
			},
		},
		{
			name:  "when the registry cannot be read, the spec is refused",
			setup: func() { s.registry(errors.New("no registry")) },
			validateFunc: func(err error) {
				s.ErrorContains(err, unread)
				s.lookup(codes.Error)
			},
		},
		{
			name: "when the stored spec cannot be read, the spec is refused",
			setup: func() {
				s.registry(nil, natsHost)
				s.store.EXPECT().Get(gomock.Any()).
					Return(clusterspec.Spec{}, uint64(0), errors.New("no NATS"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, unread)
				s.lookup(codes.Error)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			validation.RegisterLookup(validation.RuleClusterServers,
				cluster.RefuseServers(s.deps(false)))
			defer validation.RegisterLookup(validation.RuleClusterServers, nil)

			_, err := clusterspec.Parse(s.request, []byte(specYAML))

			tc.validateFunc(err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestDelete() {
	tests := []struct {
		name  string
		none  bool
		setup func()
		want  error
	}{
		{
			name:  "when the spec is at the revision, it goes",
			setup: func() { s.store.EXPECT().Delete(gomock.Any(), uint64(3)).Return(nil) },
		},
		{
			name: "when the spec changed after the read, it is ErrConflict",
			setup: func() {
				s.store.EXPECT().Delete(gomock.Any(), uint64(3)).Return(clusterspec.ErrConflict)
			},
			want: clusterspec.ErrConflict,
		},
		{
			name:  "when the controller has no bucket for the spec, it is ErrOff",
			none:  true,
			setup: func() {},
			want:  cluster.ErrOff,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			_, err := cluster.Delete(s.request, s.deps(tc.none), cluster.DeleteInput{Revision: 3})

			s.ErrorIs(err, tc.want)
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
