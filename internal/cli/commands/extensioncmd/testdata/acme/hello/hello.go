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

// Package hello is the behavior acme.hello: the greeting of a host, in a
// file that osapi manages through the building block managedfile.
package hello

import (
	"context"
	"errors"
	"io/fs"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// path is the file of the greeting.
const path = "/etc/acme/hello"

// Behavior is the definition of acme.hello.
var Behavior = behavior.Register(behavior.Define(
	"acme.hello", "The greeting of the host",
	behavior.Node,
	behavior.API,
	behavior.CLI,
	behavior.Area(types.AreaConfig),
	behavior.Requires(managedfile.Behavior),
	behavior.Platform(behavior.PlatformLinux, newLinux),
	behavior.Writes(path),
	// Root writes the file, through the steps of managedfile.
	behavior.Options(managedfile.Steps(false, path)...),
	behavior.Read("get", Get).
		Describe("Get the greeting of the host").
		Example("A host with a greeting", GetInput{}, Entry{Text: "hello\n"},
			behavior.Exists(path, "hello\n"),
		).
		Example("A host with no greeting", GetInput{}, Entry{}),
	behavior.Write("update", Update).
		AdminOnly().
		Describe("Set the greeting of the host").
		Example("A new greeting", UpdateInput{Text: "hello\n"}, Result{Changed: true},
			behavior.Wrote(path, "hello\n"),
			behavior.Reads(GetInput{}, Entry{Text: "hello\n"}),
		),
))

// GetInput is the input of get.
type GetInput struct{}

// Entry is the greeting.
type Entry struct {
	Text string `json:"text" doc:"The greeting, or empty when the host has none"`
}

// UpdateInput is the input of update.
type UpdateInput struct {
	Text string `json:"text" validate:"required" doc:"The greeting" telemetry:"attr"`
}

// Result is the output of update.
type Result struct {
	Changed bool `json:"changed" doc:"Whether the host changed"`
}

// Provider reads and writes the greeting.
type Provider interface {
	Read(ctx context.Context) (string, error)
	Write(ctx context.Context, text string) (bool, error)
}

// Get reads the greeting.
func Get(
	ctx context.Context,
	p Provider,
	_ GetInput,
) (Entry, error) {
	text, err := p.Read(ctx)

	return Entry{Text: text}, err
}

// Update writes the greeting.
func Update(
	ctx context.Context,
	p Provider,
	in UpdateInput,
) (Result, error) {
	changed, err := p.Write(ctx, in.Text)

	return Result{Changed: changed}, err
}

type linux struct {
	fs    avfs.VFS
	files managedfile.Provider
}

// newLinux builds the provider on a host where managedfile has one.
func newLinux(
	h behavior.Host,
) (Provider, error) {
	files := behavior.Require[managedfile.Provider](h, managedfile.Behavior)
	if files == nil {
		return nil, behavior.ErrUnsupported
	}

	return &linux{fs: h.FS, files: managedfile.Through(files, h, "acme.hello")}, nil
}

func (l *linux) Read(
	_ context.Context,
) (string, error) {
	data, err := l.fs.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}

	return string(data), err
}

func (l *linux) Write(
	ctx context.Context,
	text string,
) (bool, error) {
	result, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, l.files,
		managedfile.UpdateInput{Path: path, Content: text, Mode: "0644"})

	return result.Changed, err
}
