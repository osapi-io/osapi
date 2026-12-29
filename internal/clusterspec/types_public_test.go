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

package clusterspec_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/clusterspec"
)

type TypesPublicTestSuite struct {
	suite.Suite
}

func (s *TypesPublicTestSuite) TestHostRole() {
	tests := []struct {
		name  string
		role  clusterspec.HostRole
		valid bool
	}{
		{name: "when the role is agent, it is valid", role: clusterspec.RoleAgent, valid: true},
		{name: "when the role is not a component, it is not", role: "admin"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.valid, tc.role.Valid())
			s.Len(tc.role.Values(), 3)
		})
	}
}

func (s *TypesPublicTestSuite) TestLabelsOf() {
	spec := clusterspec.Spec{Hosts: []clusterspec.Host{
		{MachineID: "a", Labels: map[string]string{"group": "web"}},
		{MachineID: "b"},
	}}
	tests := []struct {
		name         string
		machineID    string
		validateFunc func(map[string]string, bool)
	}{
		{
			name:      "when the spec has the machine, they are the labels of its host",
			machineID: "a",
			validateFunc: func(got map[string]string, in bool) {
				s.Equal(map[string]string{"group": "web"}, got)
				s.True(in)
			},
		},
		{
			name:      "when its host has no labels, there are none, and the spec has it",
			machineID: "b",
			validateFunc: func(got map[string]string, in bool) {
				s.Empty(got)
				s.True(in)
			},
		},
		{
			name:      "when the spec does not have the machine, there are none",
			machineID: "c",
			validateFunc: func(got map[string]string, in bool) {
				s.Nil(got)
				s.False(in)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(spec.LabelsOf(tc.machineID))
		})
	}
}

func (s *TypesPublicTestSuite) TestPlatform() {
	tests := []struct {
		name     string
		platform clusterspec.Platform
		valid    bool
	}{
		{
			name:     "when the platform is linux/arm64, it is valid",
			platform: clusterspec.PlatformLinuxARM64,
			valid:    true,
		},
		{name: "when the platform is not of a binary, it is not", platform: "darwin/arm64"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.valid, tc.platform.Valid())
			s.Equal(
				[]clusterspec.Platform{
					clusterspec.PlatformLinuxAMD64,
					clusterspec.PlatformLinuxARM64,
				},
				tc.platform.Values(),
			)
		})
	}
}

func TestTypesPublicTestSuite(t *testing.T) {
	suite.Run(t, new(TypesPublicTestSuite))
}
