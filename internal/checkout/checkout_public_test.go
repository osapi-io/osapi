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

package checkout_test

import (
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/checkout"
)

type CheckoutPublicTestSuite struct {
	suite.Suite
}

func (s *CheckoutPublicTestSuite) TestCheck() {
	const refused = `/src is not an osapi checkout: the first line of its go.mod must be "module github.com/osapi-io/osapi"`
	tests := []struct {
		name         string
		gomod        string
		validateFunc func(err error)
	}{
		{
			name:  "when the go.mod is the module of osapi",
			gomod: "module github.com/osapi-io/osapi\n\ngo 1.25\n",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the directory has no go.mod",
			validateFunc: func(err error) {
				s.EqualError(err, refused)
			},
		},
		{
			name:  "when the go.mod is a different module",
			gomod: "module example.com/other\n",
			validateFunc: func(err error) {
				s.EqualError(err, refused)
			},
		},
		{
			name:  "when the module is a major version of osapi",
			gomod: "module github.com/osapi-io/osapi/v2\n",
			validateFunc: func(err error) {
				s.EqualError(err, refused)
			},
		},
		{
			name:  "when the module only starts with the path of osapi",
			gomod: "module github.com/osapi-io/osapi-mcp\n",
			validateFunc: func(err error) {
				s.EqualError(err, refused)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/src", 0o755))
			if tt.gomod != "" {
				s.Require().NoError(avfs.WriteFile(fs, "/src/go.mod", []byte(tt.gomod), 0o644))
			}

			tt.validateFunc(checkout.Check(fs, "/src"))
		})
	}
}

func TestCheckoutPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CheckoutPublicTestSuite))
}
