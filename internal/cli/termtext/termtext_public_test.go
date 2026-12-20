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

package termtext_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/termtext"
)

type TermtextPublicTestSuite struct {
	suite.Suite
}

func (s *TermtextPublicTestSuite) TestClean() {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "when the text is empty it is empty", in: "", want: ""},
		{
			name: "when the text has no control character it is the same",
			in:   "web-01 日本 é \ufffd",
			want: "web-01 日本 é \ufffd",
		},
		{name: "when it has a newline and a tab they stay", in: "a\n\tb", want: "a\n\tb"},
		{name: "when it has an ESC it shows", in: "a\x1bb", want: `a\x1bb`},
		{name: "when it has a CSI it shows", in: "\x1b[2Ja", want: `\x1b[2Ja`},
		{
			name: "when it has an OSC 52 it shows",
			in:   "\x1b]52;c;aGk=\a",
			want: `\x1b]52;c;aGk=\x07`,
		},
		{name: "when it has a C1 character it shows", in: "a\u009b2J", want: `a\x9b2J`},
		{name: "when it has a C1 byte it shows", in: "a\x9b2J", want: `a\x9b2J`},
		{name: "when it has another byte that is not UTF-8 it stays", in: "a\xe9", want: "a\xe9"},
		{name: "when it has a carriage return it shows", in: "a\rb", want: `a\x0db`},
		{name: "when it has a NUL and a DEL they show", in: "\x00a\x7f", want: `\x00a\x7f`},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, termtext.Clean(tc.in))
		})
	}
}

func TestTermtextPublicTestSuite(t *testing.T) {
	suite.Run(t, new(TermtextPublicTestSuite))
}
