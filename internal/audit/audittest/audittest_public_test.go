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

package audittest_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
)

type AudittestPublicTestSuite struct {
	suite.Suite
}

func (s *AudittestPublicTestSuite) TestAction() {
	tests := []struct {
		name string
		x    any
		want bool
	}{
		{
			name: "when the entry has the action",
			x:    audit.Entry{Action: "token.generate"},
			want: true,
		},
		{
			name: "when the entry has another action",
			x:    audit.Entry{Action: "token.revoke"},
		},
		{
			name: "when the value is not an entry",
			x:    "token.generate",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := audittest.Action("token.generate")
			s.Equal(tc.want, m.Matches(tc.x))
			s.Equal("is an audit entry of action token.generate", m.String())
		})
	}
}

func TestAudittestPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(AudittestPublicTestSuite))
}
