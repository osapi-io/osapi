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

package dns_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/network/dns"
	"github.com/osapi-io/osapi/internal/validation"
)

// TypesPublicTestSuite holds the rules of the input to a list that is given
// and empty, which the API and the agent decode from JSON and an example
// cannot show: JSON drops an empty list of an example.
type TypesPublicTestSuite struct {
	suite.Suite
}

func (s *TypesPublicTestSuite) TestListRules() {
	tests := []struct {
		name string
		in   dns.UpdateInput
		// want is the message of the rules that the input breaks, or "".
		want string
	}{
		{
			name: "when the list of servers is given and empty, it is refused",
			in: dns.UpdateInput{
				InterfaceName: "eth0", Servers: []string{}, SearchDomains: []string{"corp.example"},
			},
			want: "servers: has fewer than 1 items (rule min)",
		},
		{
			name: "when the list of search domains is given and empty, it is refused",
			in: dns.UpdateInput{
				InterfaceName: "eth0", Servers: []string{"192.0.2.53"}, SearchDomains: []string{},
			},
			want: "search_domains: has fewer than 1 items (rule min)",
		},
		{
			name: "when one list is absent, the other is enough",
			in:   dns.UpdateInput{InterfaceName: "eth0", Servers: []string{"192.0.2.53"}},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			msg, ok := validation.Struct(context.Background(), tc.in)
			s.Equal(tc.want, msg)
			s.Equal(tc.want == "", ok)
		})
	}
}

func TestTypesPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(TypesPublicTestSuite))
}
