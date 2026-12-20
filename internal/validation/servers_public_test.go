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

package validation_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/validation"
)

type ServersPublicTestSuite struct {
	suite.Suite
}

// serversSpec has the field of a spec that cluster_servers checks.
type serversSpec struct {
	Hosts []string `json:"hosts" validate:"required,cluster_servers,dive,min=2"`
}

func (s *ServersPublicTestSuite) TestClusterServers() {
	ctx := context.Background()
	// refuse is the check that refuses the host web-02.
	refuse := func(hosts any) string {
		for _, h := range hosts.([]string) {
			if h == "web-02" {
				return "web-02 has the role nats"
			}
		}

		return ""
	}
	tests := []struct {
		name string
		ctx  context.Context
		in   any
		// tag is the rule of in when it is one value, not a struct.
		tag  string
		want string
	}{
		{
			name: "when the context has no check, the rule passes",
			ctx:  ctx, in: serversSpec{Hosts: []string{"web-02"}},
		},
		{
			name: "when the check refuses nothing, the rules of each host run too",
			ctx:  validation.WithServers(ctx, refuse), in: serversSpec{Hosts: []string{"x"}},
			want: "hosts[0]: has fewer than 2 characters (rule min)",
		},
		{
			name: "when the check refuses the hosts, the error is on the field with the reason",
			ctx:  validation.WithServers(ctx, refuse), in: serversSpec{Hosts: []string{"web-02"}},
			want: "hosts: web-02 has the role nats (rule cluster_servers)",
		},
		{
			name: "when the value is in no struct, the refusal has no reason",
			ctx: validation.WithServers(
				ctx,
				refuse,
			),
			in:   []string{"web-02"},
			tag:  "cluster_servers",
			want: "the value is not valid (rule cluster_servers)",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, ok := validation.Struct(tc.ctx, tc.in)
			if tc.tag != "" {
				got, ok = validation.Var(tc.ctx, tc.in, tc.tag)
			}

			s.Equal(tc.want == "", ok)
			s.Equal(tc.want, got)
		})
	}
}

func TestServersPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ServersPublicTestSuite))
}
