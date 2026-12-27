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

// Package hello is the behavior acme.hello: the greeting of a host.
package hello

import (
	"context"
	"errors"
	"io/fs"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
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
	behavior.Platform(behavior.PlatformLinux, newLinux),
	behavior.Read("get", Get).
		Describe("Get the greeting of the host").
		Example("A host with a greeting", GetInput{}, Entry{Text: "hello\n"},
			behavior.Exists(path, "hello\n"),
		).
		Example("A host with no greeting", GetInput{}, Entry{}),
))

// GetInput is the input of get.
type GetInput struct{}

// Entry is the greeting.
type Entry struct {
	Text string `json:"text" doc:"The greeting, or empty when the host has none"`
}

// Provider reads the greeting.
type Provider interface {
	Read(ctx context.Context) (string, error)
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

type linux struct {
	fs avfs.VFS
}

func newLinux(
	h behavior.Host,
) (Provider, error) {
	return &linux{fs: h.FS}, nil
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
