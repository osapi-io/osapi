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

package route_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/network/route"
)

type ParsePublicTestSuite struct {
	suite.Suite
}

func (s *ParsePublicTestSuite) TestCheck() {
	tests := []struct {
		name    string
		to      string
		via     string
		wantErr string
	}{
		{
			name: "when the route is a network with a gateway of its family",
			to:   "203.0.113.0/24",
			via:  "192.0.2.1",
		},
		{
			name: "when the route is a default route",
			to:   "0.0.0.0/0",
			via:  "192.0.2.1",
			wantErr: "0.0.0.0/0 is a default route, which osapi does not write: " +
				"give the interface a gateway with osapi client node interface",
		},
		{
			name:    "when the gateway is of the other family",
			to:      "2001:db8::/32",
			via:     "192.0.2.1",
			wantErr: "the gateway 192.0.2.1 is not an address of the family of 2001:db8::/32",
		},
		{
			name:    "when the destination does not parse",
			to:      "203.0.113.0",
			via:     "192.0.2.1",
			wantErr: "203.0.113.0 is not a network in CIDR notation: invalid CIDR address: 203.0.113.0",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := route.ExportCheck(tc.to, tc.via)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func TestParsePublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ParsePublicTestSuite))
}
