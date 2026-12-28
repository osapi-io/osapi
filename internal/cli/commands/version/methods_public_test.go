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
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/version"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

func (s *MethodsPublicTestSuite) TestVersion() {
	raid := types.Extension{
		Name: "acme.raid", Kind: types.ExtensionCollector,
		Module: "github.com/acme/gohai-raid", ModuleVersion: "v1.2.0",
		Sum: "h1:raid=", SumStatus: types.SumVerified,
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
					Extensions: func(context.Context) []types.Extension { return []types.Extension{raid} },
				}, version.Input{})

				s.Require().NoError(err)
				build.Extensions = []types.Extension{raid}
				s.Equal(build, got)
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
