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

// Command gen writes the files that come from the endpoint groups, with
// groupgen: for each group that Uses a type, its gen/api.yaml, the routes in
// gen/api.go and the decoders in gen/decode.go. Then it writes
// internal/controller/endpoints/all/gen, which registers every group's
// routes. go generate in internal/controller/endpoints/all runs it.
package main

import (
	"flag"
	"fmt"
	"os"

	// The behaviors register their permissions and operations, which the
	// enums of a spec, such as the catalog's Permission, list.
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	"github.com/osapi-io/osapi/internal/cli/command/gen/genfile"
	"github.com/osapi-io/osapi/internal/controller/endpoint/gen/groupgen"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/all"
)

// module is the module of osapi.
const module = "github.com/osapi-io/osapi"

// allGen is the package that registers the routes of each group.
const allGen = "internal/controller/endpoints/all/gen"

func main() {
	root := flag.String("root", ".", "Repository root to write into")
	flag.Parse()
	if err := run(*root); err != nil {
		fmt.Fprintln(os.Stderr, "endpoint gen:", err)
		os.Exit(1)
	}
}

func run(
	root string,
) error {
	w := &genfile.Writer{Root: root}
	pkgs, err := groupgen.Write(w, module)
	if err != nil {
		return err
	}
	if err := w.Registry(
		allGen,
		groupgen.Generated,
		[]string{
			"Package gen registers the routes of every endpoint group that is served.",
		},
		pkgs,
	); err != nil {
		return err
	}

	return w.Flush()
}
