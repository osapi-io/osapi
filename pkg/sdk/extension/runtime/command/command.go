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

// Package command is the command layer of the CLI of osapi, as a generated
// gen/cli.go calls it: it registers the commands of a group, reads their
// flags and files, runs a local method, names the annotations of the
// reference page of a command and binds the flags of a process. It
// re-exports internal/cli/command, with the annotations of
// internal/cli/reference and BindFlags of internal/config, which an
// extension cannot import.
//
// It is for generated code only. An author does not call it. It has no
// promise of compatibility, because an extension generates its code again
// with the osapi that it pins, and the SDK catalog does not list it.
package command

import (
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/reference"
	"github.com/osapi-io/osapi/internal/config"
)

// The annotations of a generated command, which its reference page reads.
const (
	Permission = reference.Permission
	Notes      = reference.Notes
	Result     = reference.Result
	SubKey     = command.SubKey
)

// The functions of a generated command. A function that is not generic is a
// variable that holds the function of osapi.
var (
	AddCommands = command.AddCommands
	List        = command.List
	ReadFile    = command.ReadFile
	OpenFile    = command.OpenFile
	Secret      = command.Secret
	Secrets     = command.Secrets
	Values      = command.Values
	Run         = command.Run
	Serve       = command.Serve
	BindFlags   = config.BindFlags
)

// Strings is values as a list of T, for the flag of a []T field.
func Strings[T ~string](
	values []string,
) []T {
	return command.Strings[T](values)
}
