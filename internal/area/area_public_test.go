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

package area_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/area"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type AreaPublicTestSuite struct {
	suite.Suite
}

func TestAreaPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AreaPublicTestSuite))
}

func (s *AreaPublicTestSuite) TestAll() {
	tests := []struct {
		name string
	}{
		{name: "when each area has a label and a name once"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			seen := map[types.Area]bool{}
			names := make([]types.Area, 0, len(area.All))
			for _, a := range area.All {
				s.NotEmpty(a.Label, a.Name)
				s.False(seen[a.Name], a.Name)
				seen[a.Name] = true
				names = append(names, a.Name)
			}
			// The SDK's type has the same areas, in the same order.
			s.Equal(types.Area("").Values(), names)
		})
	}
}

func (s *AreaPublicTestSuite) TestList() {
	tests := []struct {
		name string
		want string
	}{
		{
			name: "when it lists the areas in order",
			want: "services, software, config, node, logs, networking, security, containers, objectstore, secrets, command, hardware, audit, fleet",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, area.List())
		})
	}
}
