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

// Command group writes what the endpoint layer makes from each behavior's
// endpoint group, with behaviorgen.Groups: its spec, routes, decoders and
// commands. Then it writes the full spec of the API,
// internal/controller/api/gen/api.yaml, from these specs and those of the
// endpoint groups. It runs after internal/behavior/gen, once the groups
// compile.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/osapi-io/osapi/internal/behavior/gen/behaviorgen"
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	_ "github.com/osapi-io/osapi/internal/behaviors/all/gen"
	"github.com/osapi-io/osapi/internal/cli/command/gen/filegen"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/all"
)

func main() {
	// A generated page shows each time in UTC, so it does not change
	// with the time zone of the machine that writes it.
	time.Local = time.UTC

	root := flag.String("root", ".", "the root of the repository")
	flag.Parse()
	if err := run(*root); err != nil {
		fmt.Fprintln(os.Stderr, "behavior spec:", err)
		os.Exit(1)
	}
}

func run(
	root string,
) error {
	w := &filegen.Writer{Root: root}
	specs, err := behaviorgen.Groups(w, behaviorgen.Module)
	if err != nil {
		return err
	}
	if err := behaviorgen.Full(w, specs); err != nil {
		return err
	}

	return w.Flush()
}
