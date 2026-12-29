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

package packages_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/packages"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type ReaderPublicTestSuite struct {
	suite.Suite
}

func (s *ReaderPublicTestSuite) TestList() {
	tests := []struct {
		name         string
		platform     behavior.PlatformName
		validateFunc func(list []packages.Installed, err error)
	}{
		{
			name:     "when the family has neither dpkg nor rpm, the list is skipped",
			platform: "arch",
			validateFunc: func(list []packages.Installed, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
				s.Empty(list)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			p, err := packages.ExportNewDNF(behavior.Host{Platform: tc.platform})
			s.Require().NoError(err)

			tc.validateFunc(p.List(context.Background()))
		})
	}
}

func TestReaderPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReaderPublicTestSuite))
}
