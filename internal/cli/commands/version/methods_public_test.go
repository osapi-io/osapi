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

package version_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/cli/commands/version"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

func (s *MethodsPublicTestSuite) TestVersion() {
	raid := collectors.Item{
		Name: "acme.raid", Kind: "collector",
		Module: "github.com/acme/gohai-raid", ModuleVersion: "v1.2.0",
	}
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "it is the build info, with the extensions of the binary",
			validateFunc: func() {
				build := version.Info{Version: "v1.2.3", Commit: "abc", Platform: "linux/amd64"}

				got, err := version.Version(context.Background(), version.Deps{
					Build:      func() version.Info { return build },
					Extensions: func() ([]collectors.Item, error) { return []collectors.Item{raid}, nil },
				}, version.Input{})

				s.Require().NoError(err)
				build.Extensions = []collectors.Item{raid}
				s.Equal(build, got)
			},
		},
		{
			name: "when the list of the extensions fails, it is the error",
			validateFunc: func() {
				_, err := version.Version(context.Background(), version.Deps{
					Build:      func() version.Info { return version.Info{} },
					Extensions: func() ([]collectors.Item, error) { return nil, errors.New("no catalog") },
				}, version.Input{})

				s.EqualError(err, "no catalog")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
