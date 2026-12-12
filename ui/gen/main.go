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

// Command gen writes the rows that the CLI prints for each example of each
// method of a behavior that the API serves, to ui/src/test/gen/cli-rows.json.
// Each example is the response of the fleet, as the docs pages show it: the
// rows of web-01 and web-02, and arch-01 skipped. The test of
// GenericRowsResult renders the same response from the method of the
// catalog, and compares its rows with the rows of the CLI.
package main

//go:generate go run . --root ../..

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behavior/command"
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	"github.com/osapi-io/osapi/internal/controller/endpoints/catalog"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// file is the golden file, from the root of the repository.
const file = "ui/src/test/gen/cli-rows.json"

// hostFS is the filesystem that the generator writes.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// method is what GenericRowsResult reads of a method of the catalog, and
// the rows that the CLI prints for each of its examples.
type method struct {
	Behavior   string           `json:"behavior"`
	Name       string           `json:"name"`
	Kind       types.MethodKind `json:"kind"`
	HTTPMethod string           `json:"http_method"`
	Columns    []catalog.Column `json:"columns"`
	Examples   []example        `json:"examples"`
}

// example is the response of the fleet to one example, and what the CLI
// prints for it: the table, and the hosts under Details.
type example struct {
	Doc      string         `json:"doc"`
	Response command.Result `json:"response"`
	Headers  []string       `json:"headers"`
	Rows     [][]string     `json:"rows"`
	Errors   []hostError    `json:"errors"`
}

// hostError is a host that the CLI lists under Details: skipped or err.
type hostError struct {
	Hostname string `json:"hostname"`
	Status   string `json:"status"`
	Message  string `json:"message"`
}

func main() {
	root := flag.String("root", ".", "The root of the osapi repository")
	flag.Parse()
	if err := write(filepath.Join(*root, file)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// write writes the rows of each example to path. The CLI prints a time in
// local time and a status in color, so the file has UTC and no color, the
// same on each host.
func write(
	path string,
) error {
	time.Local = time.UTC
	lipgloss.SetColorProfile(termenv.Ascii)

	defs := map[string]catalog.Method{}
	noRuns := func(*behavior.Behavior) []behaviortest.ChainRun { return nil }
	for _, cb := range catalog.Behaviors(behavior.All(), noRuns) {
		for _, cm := range cb.Methods {
			defs[cb.Name+"."+cm.Name] = cm
		}
	}

	out := []method{}
	for _, b := range behavior.All() {
		if !b.API {
			continue
		}
		for _, m := range b.Methods {
			def := defs[b.Name+"."+m.Name]
			got := method{
				Behavior:   b.Name,
				Name:       def.Name,
				Kind:       def.Kind,
				HTTPMethod: def.HTTPMethod,
				Columns:    def.Columns,
				Examples:   []example{},
			}
			for _, ex := range m.Examples {
				one, ok := command.ExampleResult(m, ex.Output)
				if !ok {
					continue
				}
				fleet := command.FleetResult(one)
				table := command.Table(m, fleet)
				e := example{
					Doc:      ex.Doc,
					Response: fleet,
					Headers:  table.Headers,
					Rows:     table.Rows,
					Errors:   []hostError{},
				}
				for _, he := range table.Errors {
					e.Errors = append(e.Errors, hostError{he.Hostname, he.Status, he.Message})
				}
				got.Examples = append(got.Examples, e)
			}
			if len(got.Examples) > 0 {
				out = append(out, got)
			}
		}
	}

	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the rows: %w", err)
	}
	if err := atomicfile.Write(
		context.Background(),
		hostFS,
		path,
		append(data, '\n'),
		0o644,
	); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	return nil
}
