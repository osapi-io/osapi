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
	"context"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	behaviorMocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the store has the object, it is the answer",
			validateFunc: func() {
				p := mocks.NewMockProvider(gomock.NewController(s.T()))
				p.EXPECT().Object(gomock.Any(), "a").Return(object.Object{Name: "a"}, nil)
				got, err := object.Get(context.Background(), p, object.GetInput{Name: "a"})
				s.Require().NoError(err)
				s.Equal(object.Object{Name: "a"}, got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodsPublicTestSuite) TestNoObjectStore() {
	tests := []struct {
		name string
		h    behavior.Host
	}{
		{name: "an agent with no object store reads none"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := internalbehavior.Lookup(object.Behavior.Name()).
				Provider(internalbehavior.PlatformDebian, tc.h)
			s.ErrorIs(err, behavior.ErrUnsupported)
		})
	}
}

func (s *MethodsPublicTestSuite) TestOpen() {
	tests := []struct {
		name         string
		validateFunc func(r io.ReadCloser, size int64, ct types.ContentType, err error)
	}{
		{
			name: "when the store has the object, it streams from the store",
			validateFunc: func(r io.ReadCloser, size int64, ct types.ContentType, err error) {
				s.Require().NoError(err)
				s.Equal(int64(1), size)
				s.Equal(types.ContentRaw, ct)
				data, err := io.ReadAll(r)
				s.Require().NoError(err)
				s.Equal("x", string(data))
				s.NoError(r.Close())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			objects := behaviorMocks.NewMockObjects(gomock.NewController(s.T()))
			objects.EXPECT().Open(gomock.Any(), "a").
				Return(io.NopCloser(strings.NewReader("x")), int64(1), types.ContentRaw, nil)
			p, err := internalbehavior.Lookup(object.Behavior.Name()).
				Provider(internalbehavior.PlatformDebian, behavior.Host{Objects: objects})
			s.Require().NoError(err)

			r, err := object.Get(context.Background(), p.(object.Provider),
				object.GetInput{Name: "a", Stream: true})

			tc.validateFunc(r, r.Size, r.ContentType, err)
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
