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

package extension_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoints/extension"
	"github.com/osapi-io/osapi/internal/controller/endpoints/extension/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl       *gomock.Controller
	jobs       *mocks.MockJobs
	extensions *mocks.MockExtensions
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.jobs = mocks.NewMockJobs(s.ctrl)
	s.extensions = mocks.NewMockExtensions(s.ctrl)
	// The check of each hash says verified for a hash, and devel for none.
	s.extensions.EXPECT().Verify(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, items []types.Extension) []types.Extension {
			out := append([]types.Extension(nil), items...)
			for i := range out {
				out[i].SumStatus = types.SumVerified
				if out[i].Sum == "" {
					out[i].SumStatus = types.SumDevel
				}
			}

			return out
		}).AnyTimes()
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func (s *MethodsPublicTestSuite) deps() extension.Deps {
	return extension.Deps{Jobs: s.jobs, Extensions: s.extensions}
}

// ext is an extension of the tests at version, with a hash of the version.
func ext(
	name string,
	version string,
) types.Extension {
	return types.Extension{
		Name: name, Kind: types.ExtensionBehavior,
		Module: "github.com/acme/osapi-backup", ModuleVersion: version, Sum: "h1:" + version,
	}
}

var errBoom = errors.New("nats: timeout")

func (s *MethodsPublicTestSuite) TestList() {
	fleet := func() {
		s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
			{
				Hostname: "web-02",
				Extensions: []types.Extension{
					ext("acme.backup", "v0.10.0"),
					ext("acme.zip", "v1.0.0"),
				},
			},
			{Hostname: "web-01", Extensions: []types.Extension{ext("acme.backup", "v0.4.0")}},
			{Hostname: "web-03", Extensions: []types.Extension{ext("acme.backup", "v0.10.0")}},
		}, nil)
		s.jobs.EXPECT().ListComponents(gomock.Any()).Return([]job.ComponentRegistration{
			{
				Type: "controller", Hostname: "controller-1",
				Extensions: []types.Extension{ext("acme.backup", "v0.10.0")},
			},
			{
				Type:       "nats",
				Hostname:   "nats-1",
				Extensions: []types.Extension{ext("acme.nats", "v1")},
			},
		}, nil)
	}
	tests := []struct {
		name         string
		scope        []string
		setup        func()
		validateFunc func(extension.ListResponse, error)
	}{
		{
			name: "when the fleet has extensions, each version is an item with its hosts, " +
				"by name and then by version",
			setup: fleet,
			validateFunc: func(got extension.ListResponse, err error) {
				s.Require().NoError(err)
				s.Equal(3, got.TotalItems)
				s.Equal(extension.Item{
					Name: "acme.backup", Kind: types.ExtensionBehavior, Vendor: "acme",
					Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0",
					Sum: "h1:v0.4.0", SumStatus: types.SumVerified, Hosts: []string{"web-01"},
				}, got.Items[0])
				s.Equal(extension.Item{
					Name: "acme.backup", Kind: types.ExtensionBehavior, Vendor: "acme",
					Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.10.0",
					Sum: "h1:v0.10.0", SumStatus: types.SumVerified,
					Hosts: []string{"web-02", "web-03"}, Controllers: []string{"controller-1"},
				}, got.Items[1])
				s.Equal("acme.zip", got.Items[2].Name)
				s.Equal([]string{"web-02"}, got.Items[2].Hosts)
			},
		},
		{
			name:  "when the token has a scope, only the agents of its hosts count, and no controller",
			scope: []string{"web-02"},
			setup: fleet,
			validateFunc: func(got extension.ListResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
				s.Equal([]string{"web-02"}, got.Items[0].Hosts)
				s.Empty(got.Items[0].Controllers)
			},
		},
		{
			name: "when a version has two hashes, as two builds of one checkout, each is an item",
			setup: func() {
				devel := ext("acme.backup", "(devel)")
				other := devel
				other.Sum = "h1:other="
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{Hostname: "web-01", Extensions: []types.Extension{devel}},
					{Hostname: "web-02", Extensions: []types.Extension{other}},
				}, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil)
			},
			validateFunc: func(got extension.ListResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
			},
		},
		{
			name: "when no host has an extension, the list is empty, not null",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil)
			},
			validateFunc: func(got extension.ListResponse, err error) {
				s.Require().NoError(err)
				s.NotNil(got.Items)
				s.Zero(got.TotalItems)
			},
		},
		{
			name: "when the agents cannot be read, it is the error",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ extension.ListResponse, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the controllers cannot be read, it is the error",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ extension.ListResponse, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			ctx := authtoken.WithTargets(context.Background(), tc.scope)
			tc.validateFunc(extension.List(ctx, s.deps(), extension.ListInput{}))
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) { suite.Run(t, new(MethodsPublicTestSuite)) }
