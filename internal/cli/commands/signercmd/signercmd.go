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

// Package signercmd is the signer group: osapi controller signer start,
// which runs the signer of the controller. The package is not named signer,
// which is the signer itself.
package signercmd

import "github.com/osapi-io/osapi/internal/cli/command"

// Group is the signer group's definition, Under controller: its method is
// osapi controller signer start.
var Group = command.Register(command.Define(
	"signer", "Run the signer, which holds the keys of the controller",
	command.Under(command.ParentController),
	command.Uses[Deps](),
	command.Config("signer", Defaults),
	command.Process("start").
		Short("Start the signer of the controller").
		Long("The signer holds the controller key, the build key and the key of each\n"+
			"vault of type nats. The controller cannot read them: it asks the signer\n"+
			"for each use, on the socket of signer.socket. The signer answers only the\n"+
			"user of signer.peer. `osapi install` runs it as the service osapi-signer.\n"+
			"Refer to [3. Controller](../../../../operate/controller.md).").
		Example("").
		Logs(StartLogs...).
		Flag("signer.socket").
		Setup(Start),
))
