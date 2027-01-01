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
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

type SpecPublicTestSuite struct {
	suite.Suite
}

func TestSpecPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SpecPublicTestSuite))
}

func (s *SpecPublicTestSuite) TestSameSpec() {
	tests := []struct {
		name         string
		old          client.ClusterSpec
		data         []byte
		validateFunc func(got bool)
	}{
		{
			name: "when the JSON and the spec have no fields, it is the same",
			data: []byte(`{}`),
			validateFunc: func(got bool) {
				s.True(got)
			},
		},
		{
			name: "when the JSON and the spec have the same host, it is the same",
			old: client.ClusterSpec{
				Hosts: []client.ClusterHost{{MachineID: "agent1"}},
			},
			data: []byte(`{"hosts":[{"machine_id":"agent1"}]}`),
			validateFunc: func(got bool) {
				s.True(got)
			},
		},
		{
			name: "when the JSON has a host that the spec does not have, it is different",
			data: []byte(`{"hosts":[{"machine_id":"agent1"}]}`),
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
		{
			name: "when the JSON does not decode, it is different",
			data: []byte("x"),
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(cluster.SameSpec(tt.old, tt.data))
		})
	}
}
