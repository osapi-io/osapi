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

// Package extensioncmd is the extension group: osapi extension generate, which
// runs the generators of osapi in an extension module.
package extensioncmd

import "github.com/osapi-io/osapi/internal/cli/command"

// Group is the extension group's definition: the commands of an author of an
// extension of osapi.
var Group = command.Register(command.Define(
	"extension", "Generate the code of an extension module of osapi, for authors",
	command.Uses[Deps](),
	command.Method[GenerateInput, GenerateOutput]("generate").
		Short("Run the generators of osapi in an extension module").
		Long("An extension module defines its behaviors and its endpoint groups on\n"+
			"pkg/sdk/extension, as osapi defines its own. The generators of osapi\n"+
			"write the gen package of each: the endpoint group of a behavior, its\n"+
			"spec, its routes, its decoders, its commands and their tests. Run it in\n"+
			"the directory of the go.mod of the module, and commit what it writes,\n"+
			"as osapi commits its own generated code.\n\n"+
			"A generator sees only the parts that its own program links. Thus the\n"+
			"command builds a program of the generators that links each package of\n"+
			"the module, with the builder of osapi xbuild, and runs it. It runs two\n"+
			"passes, because the second reads the endpoint group of each behavior,\n"+
			"which the gen package of the first registers. The program links the\n"+
			"osapi that the module requires: its version, or the directory of a\n"+
			"replace. Thus the module pins osapi with a tool directive, and runs\n"+
			"go tool osapi extension generate. The go command must be on PATH.\n\n"+
			"The first pass links each package of the module that imports no gen\n"+
			"package of the module, such as the package of a behavior. The second\n"+
			"pass also links the gen packages that the first wrote. Neither links a\n"+
			"package that imports a gen package, such as the package that osapi\n"+
			"xbuild --with names.\n\n"+
			"It refuses a module that registers no part. A module whose parts have\n"+
			"no generated code, such as one with only a reconciler, has nothing to\n"+
			"generate, and gets only the step of osapi xbuild.\n\n"+
			"It prints the module, the osapi that it generated with, the parts of\n"+
			"the module, each gen package, and the steps after it. It writes no audit entry: it changes no\n"+
			"host and no store of osapi. With tracing on, the run is a span\n"+
			"extension.generate, with a span for each run of the go command and each\n"+
			"pass.").
		Example("").
		Prints(sampleGenerate).
		Example("--dir ../osapi-hello --json").
		Fails("an empty --dir", GenerateInput{}).
		NoAudit("writes the generated files of an extension module that the author names, which is not a state of osapi").
		Handle(Generate),
))
