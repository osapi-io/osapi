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

package types_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type AreaPublicTestSuite struct {
	suite.Suite
}

func (s *AreaPublicTestSuite) TestValid() {
	tests := []struct {
		name         string
		area         types.Area
		validateFunc func(valid bool)
	}{
		{
			name:         "when the area is one of Values",
			area:         types.AreaConfig,
			validateFunc: func(valid bool) { s.True(valid) },
		},
		{
			name:         "when the area is not one of Values",
			area:         "kitchen",
			validateFunc: func(valid bool) { s.False(valid) },
		},
		{
			name:         "when the area is empty",
			area:         "",
			validateFunc: func(valid bool) { s.False(valid) },
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(tt.area.Valid())
		})
	}
}

func TestAreaPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AreaPublicTestSuite))
}
