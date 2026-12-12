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
// method of a behavior that the API serves, and of cells, to
// ui/src/test/gen/cli-rows.json. Each example is the response of the fleet,
// as the docs pages show it: the rows of web-01 and web-02, and arch-01
// skipped. The test of GenericRowsResult renders the same response from the
// method of the catalog, at the same now, and compares its rows with the
// rows of the CLI.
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
	clicommand "github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/controller/endpoints/catalog"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// file is the golden file, from the root of the repository.
const file = "ui/src/test/gen/cli-rows.json"

// hostFS is the filesystem that the generator writes.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// now is the clock of the CLI and of the test: an age is the time from a
// value to now, so it is the same on each run.
var now = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

// cell is a row of cells, a behavior that no host runs. Its fields are the
// cells that no behavior of the API has yet, so that the test covers them.
type cell struct {
	Name   string     `json:"name,omitempty"   doc:"The name of the service"`
	Since  *time.Time `json:"since,omitempty"  doc:"When it started"             render:"age"`
	Uptime int        `json:"uptime,omitempty" doc:"How long it ran, in seconds" render:"age"`
	Port   int        `json:"port,omitempty"   doc:"The port that it listens on"               prefix:":"`
	Note   string     `json:"note,omitempty"   doc:"What it is for"                                       none:"none"`
	Seen   time.Time  `json:"seen"             doc:"When it was last seen"       render:"time"            none:"never"`
	// Checked has no render tag: the CLI prints a time as a time.
	Checked time.Time `json:"checked" doc:"When it was last checked"`
}

// cells has an age from a time and from a number of seconds, a prefix, a
// time with and with no render tag, and a row that has only the text of a
// none tag, where the zero time is no value.
var cells = behavior.Define(
	"cells",
	"The cells that no behavior of the API has yet",
	behavior.Node,
	behavior.API,
	behavior.Read("list", func(context.Context, struct{}, struct{}) ([]cell, error) {
		return nil, nil
	}).Example("A service, and a row with only its none text", struct{}{}, []cell{
		{
			Name:    "web",
			Since:   new(now.Add(-76 * time.Hour)),
			Uptime:  4500,
			Port:    8080,
			Note:    "api",
			Seen:    now.Add(-30 * time.Second),
			Checked: now.Add(-90 * time.Second),
		},
		{},
	}),
)

// rows is the file: the clock of the rows, and each method.
type rows struct {
	Now     time.Time `json:"now"`
	Methods []method  `json:"methods"`
}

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
// local time, an age from the time of the host and a status in color, so
// the file has UTC, now and no color, the same on each host and each run.
func write(
	path string,
) error {
	time.Local = time.UTC
	clicommand.SetNow(now)
	lipgloss.SetColorProfile(termenv.Ascii)

	all := append(behavior.All(), cells)
	defs := map[string]catalog.Method{}
	noRuns := func(*behavior.Behavior) []behaviortest.ChainRun { return nil }
	for _, cb := range catalog.Behaviors(all, noRuns) {
		for _, cm := range cb.Methods {
			defs[cb.Name+"."+cm.Name] = cm
		}
	}

	out := rows{Now: now, Methods: []method{}}
	for _, b := range all {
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
				out.Methods = append(out.Methods, got)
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
