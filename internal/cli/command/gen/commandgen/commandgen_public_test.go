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
	"io"
	"testing"

	"github.com/dave/jennifer/jen"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/command/gen/commandgen"
)

type CommandgenPublicTestSuite struct {
	suite.Suite
}

type uploadIn struct {
	Data []byte `json:"data" doc:"Éclair bytes to send."`
}

type streamIn struct {
	Sha256 string    `json:"sha256" in:"query" doc:"The SHA-256."`
	File   io.Reader `json:"file"   in:"body"  doc:"The bytes to stream."`
}

type accentIn struct {
	Ñame string `json:"name" doc:"The name."`
}

// limits is a struct of flags.
type limits struct {
	MemoryReservation string `json:"memory_reservation" doc:"The memory to keep."`
}

type limitsIn struct {
	Limits limits `json:"limits"`
}

func (s *CommandgenPublicTestSuite) TestCommands() {
	tests := []struct {
		name  string
		group command.Group
		want  []string
		lacks []string
	}{
		{
			name:  "when the help of a file field starts with a multibyte letter, it keeps the letter",
			group: command.Define("zzupload", "Upload", command.Method[uploadIn, node]("send")),
			want:  []string{"Path to the local file with éclair bytes to send"},
		},
		{
			name:  "when a field is a stream, its flag opens the file, and its SHA-256 is no flag",
			group: command.Define("zzstream", "Stream", command.Method[streamIn, node]("send")),
			want: []string{
				`fileFile, ok := command.OpenFile(file)`,
				`_ = fileFile.Close()`,
				`File: fileFile`,
				"Path to the local file with the bytes to stream",
			},
			lacks: []string{`"sha256"`, "Sha256:"},
		},
		{
			name: "when a local method is deprecated, its command has the message of cobra",
			group: command.Define("zzold", "Old", command.Method[accentIn, node]("get").
				Deprecated("removed in v0.6.0; use osapi zznew get")),
			want: []string{`Deprecated: "removed in v0.6.0; use osapi zznew get"`},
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
		{
			name:  "when a field is a struct of flags, each field is a flag, and the struct is built from them",
			group: command.Define("zzlimits", "Limits", command.Method[limitsIn, node]("set")),
			want: []string{
				`limitsMemoryReservation, _ := cmd.Flags().GetString("limits-memory-reservation")`,
				`Limits: commandgentest.limits{MemoryReservation: limitsMemoryReservation}`,
				`Flags().String("limits-memory-reservation", "", "The memory to keep")`,
			},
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
			for _, w := range tc.lacks {
				s.NotContains(got, w)
			}
		})
	}
}

func TestCommandgenPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CommandgenPublicTestSuite))
}
