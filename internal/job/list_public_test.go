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

package job_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/job"
)

type ListPublicTestSuite struct {
	suite.Suite
}

func (suite *ListPublicTestSuite) TestListOf() {
	tests := []struct {
		name         string
		ctx          context.Context
		validateFunc func(string, int)
	}{
		{
			name: "when the context has the cut of a list, it gives the match and the limit",
			ctx:  job.WithList(context.Background(), "nginx*", 20),
			validateFunc: func(match string, limit int) {
				suite.Equal("nginx*", match)
				suite.Equal(20, limit)
			},
		},
		{
			name: "when the context has no cut, it gives none",
			ctx:  context.Background(),
			validateFunc: func(match string, limit int) {
				suite.Empty(match)
				suite.Zero(limit)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			tc.validateFunc(job.ListOf(tc.ctx))
		})
	}
}

func TestListPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ListPublicTestSuite))
}
