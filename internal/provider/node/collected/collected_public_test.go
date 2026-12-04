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

package collected_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/provider/node/collected"
)

type CollectedPublicTestSuite struct {
	suite.Suite
}

func TestCollectedPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(CollectedPublicTestSuite))
}

type info struct{ Name string }

func (s *CollectedPublicTestSuite) TestAs() {
	tests := []struct {
		name         string
		got          any
		err          error
		validateFunc func(*info, error)
	}{
		{
			name: "a result of the type is the result",
			got:  &info{Name: "ubuntu"},
			validateFunc: func(got *info, err error) {
				s.Require().NoError(err)
				s.Equal("ubuntu", got.Name)
			},
		},
		{
			name: "a collector that failed is the error",
			err:  errors.New("no file"),
			validateFunc: func(_ *info, err error) {
				s.EqualError(err, "get platform: no file")
			},
		},
		{
			name: "a result of a different type is an error, not a panic",
			got:  "ubuntu",
			validateFunc: func(_ *info, err error) {
				s.EqualError(err, "get platform: the collector gave string")
			},
		},
		{
			name: "a nil result of the type is an error, not a panic",
			got:  (*info)(nil),
			validateFunc: func(_ *info, err error) {
				s.EqualError(err, "get platform: the collector gave *collected_test.info")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(collected.As[info](tc.got, tc.err, "platform"))
		})
	}
}
