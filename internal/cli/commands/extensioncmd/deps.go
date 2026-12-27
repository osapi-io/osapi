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

package extensioncmd

import (
	"context"
	"runtime/debug"

	"github.com/avfs/avfs"
	"github.com/osapi-io/gohai/pkg/gohai/extensiontest"

	"github.com/osapi-io/osapi/internal/behavior/collectors"
)

// Deps is what the commands of osapi extension use.
type Deps struct {
	// FS is the file system of this computer: the module and the build of
	// the program of the generators.
	FS avfs.VFS
	// Run runs the command name with args and the variables of env added to
	// the environment of this process, and returns its standard output, as
	// xbuildcmd.Run does.
	Run func(ctx context.Context, env []string, name string, args ...string) ([]byte, error)
	// Tracer starts the tracer of the command, and gives the function that
	// flushes its spans.
	Tracer func(ctx context.Context, name string) (func(context.Context) error, error)
	// Collectors are the gohai extensions of the binary, as items of gohai
	// extension list.
	Collectors func() ([]collectors.Item, error)
	// CollectorSpecs are the gohai extensions of the binary, each with the
	// fields and the reads of its fact.
	CollectorSpecs func() ([]collectors.Spec, error)
	// CollectorProblems are the rules that the gohai extensions of the
	// binary break.
	CollectorProblems func() []extensiontest.Problem
	// CreateCollector writes the module of a gohai extension with gohai's
	// create, in dir with module when they are not "", and gives each file.
	CreateCollector func(name string, dir string, module string) ([]string, error)
	// Build is the build information of the binary, which has the module of
	// the package of each part.
	Build func() (*debug.BuildInfo, bool)
	// Version is the release version of this osapi, such as v1.4.0, or ""
	// for a development build, whose version go get cannot fetch.
	Version func() string
}
