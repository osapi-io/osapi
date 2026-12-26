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
package commandgen_test

import (
	"fmt"
	"testing"

	"github.com/dave/jennifer/jen"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/command"
	commandgen "github.com/osapi-io/osapi/internal/cli/command/gen"
)

type CommandgenPublicTestSuite struct {
	suite.Suite
}

type uploadIn struct {
	Data []byte `json:"data" doc:"Éclair bytes to send."`
}

type accentIn struct {
	Ñame string `json:"name" doc:"The name."`
}

func (s *CommandgenPublicTestSuite) TestCommands() {
	tests := []struct {
		name  string
		group command.Group
		want  []string
	}{
		{
			name:  "when the help of a file field starts with a multibyte letter, it keeps the letter",
			group: command.Define("zzupload", "Upload", command.Method[uploadIn, node]("send")),
			want:  []string{"Path to the local file with éclair bytes to send"},
		},
		{
			name:  "when a field name starts with a multibyte letter, its local keeps the letter",
			group: command.Define("zzaccent", "Accent", command.Method[accentIn, node]("get")),
			want:  []string{"ñame, _ :="},
		},
		{
			name:  "when the group is an extension's vendor.name, the variable has no dot",
			group: command.Define("acme.hello", "Hello", command.Method[accentIn, node]("get")),
			want:  []string{"var acmeHelloGetCmd = "},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			f := jen.NewFile("gen")
			commandgen.Commands(f, tc.group, jen.Qual("zz", "Group"))
			got := fmt.Sprintf("%#v", f)
			for _, w := range tc.want {
				s.Contains(got, w)
			}
		})
	}
}

func TestCommandgenPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CommandgenPublicTestSuite))
}
