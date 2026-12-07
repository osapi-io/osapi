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

package health_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/controller/health"
)

type TypesPublicTestSuite struct {
	suite.Suite
}

func TestTypesPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(TypesPublicTestSuite))
}

func (s *TypesPublicTestSuite) TestError() {
	tests := []struct {
		name string
		keys map[string]error
		want string
	}{
		{
			name: "when one entry is left out, it counts one",
			keys: map[string]error{"agents.web-01": errors.New("kv: timeout")},
			want: "left out 1 registry entries that could not be read",
		},
		{
			name: "when two entries are left out, it counts two",
			keys: map[string]error{
				"agents.web-01":     errors.New("kv: timeout"),
				"controller.ctl-01": errors.New("unexpected end of JSON input"),
			},
			want: "left out 2 registry entries that could not be read",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.EqualError(&health.SkippedEntriesError{Keys: tc.keys}, tc.want)
		})
	}
}
