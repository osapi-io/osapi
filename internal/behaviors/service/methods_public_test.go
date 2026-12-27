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

package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

func (s *MethodsPublicTestSuite) TestContainer() {
	tests := []struct {
		name string
		call func(context.Context, service.Provider) error
	}{
		{
			name: "a deploy is unsupported",
			call: func(ctx context.Context, p service.Provider) error {
				_, err := p.Deploy(ctx, service.Unit{Name: "app"}, true)

				return err
			},
		},
		{
			name: "a remove is unsupported",
			call: func(ctx context.Context, p service.Provider) error {
				_, err := p.Remove(ctx, "app")

				return err
			},
		},
		{
			name: "an action is unsupported",
			call: func(ctx context.Context, p service.Provider) error {
				_, err := p.Act(ctx, "start", "app")

				return err
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			p, err := internalbehavior.Lookup(service.Behavior.Name()).
				Provider(internalbehavior.PlatformLinux, behavior.Host{Container: true})
			s.Require().NoError(err)
			s.ErrorIs(tc.call(context.Background(), p.(service.Provider)), behavior.ErrUnsupported)
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
