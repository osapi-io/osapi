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

package join_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/join"
	"github.com/osapi-io/osapi/internal/validation"
)

type RulesPublicTestSuite struct {
	suite.Suite
}

// TestRules runs inputs through the rules that the package declares.
func (s *RulesPublicTestSuite) TestRules() {
	tests := []struct {
		name         string
		labels       map[string]string
		expires      string
		validateFunc func(msg string, ok bool)
	}{
		{
			name:    "when the expiry and the labels are valid, it passes",
			expires: "1h",
			labels:  map[string]string{"group": "web.dev"},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:    "when the expiry is zero, it is refused",
			expires: "0s",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"0s" is not a duration of more than zero`)
			},
		},
		{
			name:    "when a label key is not a key, it is refused",
			expires: "1h",
			labels:  map[string]string{"a b": "web"},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"a b" is not a label key`)
			},
		},
		{
			name:    "when a label value is not a value, it is refused",
			expires: "1h",
			labels:  map[string]string{"group": "web."},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"web." is not a label value`)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(validation.Struct(context.Background(), join.CreateInput{
				Expires: tt.expires, Uses: 1, Labels: tt.labels, Transport: "nats",
			}))
		})
	}
}

func TestRulesPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RulesPublicTestSuite))
}
