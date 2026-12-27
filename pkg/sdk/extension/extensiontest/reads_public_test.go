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

package extensiontest_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
)

type ReadsPublicTestSuite struct {
	suite.Suite
}

func (s *ReadsPublicTestSuite) TestReadsThroughRunCmd() {
	tests := []struct {
		name         string
		out          string
		err          error
		validateFunc func(out []byte, err error)
	}{
		{
			name: "when the program prints, the read gets its output",
			out:  "web-01\n",
			validateFunc: func(out []byte, err error) {
				s.NoError(err)
				s.Equal("web-01\n", string(out))
			},
		},
		{
			name: "when the program fails, the read gets its error",
			err:  errors.New("no such program"),
			validateFunc: func(_ []byte, err error) {
				s.ErrorContains(err, "no such program")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := mocks.NewMockExec(gomock.NewController(s.T()))
			m.EXPECT().RunCmd(gomock.Any(), "hostname", []string{"-f"}).Return(tc.out, tc.err)
			extensiontest.ReadsThroughRunCmd(m)
			tc.validateFunc(m.RunReadCmd(context.Background(), "hostname", []string{"-f"}))
		})
	}
}

func TestReadsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReadsPublicTestSuite))
}
