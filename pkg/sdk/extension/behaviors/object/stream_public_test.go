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

package object_test

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type StreamPublicTestSuite struct {
	suite.Suite
}

// closer is a stream that records its close, and gives err from it.
type closer struct {
	io.Reader
	closed bool
	err    error
}

func (c *closer) Close() error {
	c.closed = true

	return c.err
}

func (s *StreamPublicTestSuite) TestStream() {
	tests := []struct {
		name         string
		closeErr     error
		validateFunc func(o object.Object, c *closer)
	}{
		{
			name: "when the stream is read and closed, it gives its content and closes",
			validateFunc: func(o object.Object, c *closer) {
				s.Equal("a", o.Name)
				s.Equal(int64(1), o.Size)
				s.Equal(types.ContentTemplate, o.ContentType)
				s.Empty(o.Content)
				data, err := io.ReadAll(o)
				s.Require().NoError(err)
				s.Equal("x", string(data))
				s.NoError(o.Close())
				s.True(c.closed)
			},
		},
		{
			name:     "when the close of the stream fails, it gives the error",
			closeErr: errors.New("boom"),
			validateFunc: func(o object.Object, c *closer) {
				s.EqualError(o.Close(), "boom")
				s.True(c.closed)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := &closer{Reader: strings.NewReader("x"), err: tc.closeErr}

			tc.validateFunc(object.Stream("a", 1, types.ContentTemplate, c), c)
		})
	}
}

func TestStreamPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StreamPublicTestSuite))
}
