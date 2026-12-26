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

package skill

import (
	"context"
	"fmt"
	"strings"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/skills"
)

// List is each skill this binary has.
func List(
	_ context.Context,
	d Deps,
	_ ListInput,
) (ListOutput, error) {
	all, err := skills.Catalog(d.Installed, d.Dev)
	if err != nil {
		return ListOutput{}, err
	}

	return ListOutput{Items: all}, nil
}

// Get is a skill's SKILL.md, or one of its reference files.
func Get(
	_ context.Context,
	d Deps,
	in GetInput,
) (GetOutput, error) {
	data, err := skills.Read(d.Installed, d.Dev, in.Name, in.Reference)
	if err != nil {
		return GetOutput{}, fmt.Errorf("%w: run osapi skill list", err)
	}

	return GetOutput{Name: in.Name, Reference: in.Reference, Content: string(data)}, nil
}

// Install installs the skills of the binary for each tool, claude without one.
// With Check, it changes no file, and fails when a file is not current.
func Install(
	_ context.Context,
	d Deps,
	in InstallInput,
) (InstallOutput, error) {
	names := in.Tools
	if len(names) == 0 {
		names = []Tool{ToolClaude}
	}
	root := in.Path
	if root == "" {
		root = "."
	}
	tools := make([]skills.Tool, 0, len(names))
	for _, n := range names {
		tools = append(tools, skills.Tools[string(n)])
	}

	results, err := skills.Install(d.FS, root, tools, d.Installed, d.Version(), in.Check)
	if err != nil {
		return InstallOutput{}, err
	}
	changed := 0
	for _, r := range results {
		if r.Status != skills.Unchanged {
			changed++
		}
	}
	out := InstallOutput{
		Version: d.Version(),
		Tools:   names,
		Check:   in.Check,
		Changed: changed,
		Files:   results,
		Next:    installNext(root, names, in.Check, changed),
	}
	if in.Check && changed > 0 {
		return out, command.Fail()
	}

	return out, nil
}

// installNext are the steps after an install of tools into root: after an
// install, commit the files and check them in CI; after a check that found
// a file that is not current, install. A check that found none has no step.
func installNext(
	root string,
	tools []Tool,
	check bool,
	changed int,
) []Step {
	run := "osapi skill install"
	if root != "." {
		run += " --path " + root
	}
	names := make([]string, 0, len(tools))
	for _, t := range tools {
		names = append(names, string(t))
	}
	run += " --tool " + strings.Join(names, ",")
	switch {
	case check && changed > 0:
		return []Step{{Step: run}}
	case check:
		return []Step{}
	default:
		return []Step{
			{Step: "commit the files that changed"},
			{Step: run + " --check, in CI after each upgrade of osapi"},
		}
	}
}
