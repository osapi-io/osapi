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

package xbuildcmd

import (
	"context"
	"io"
	"runtime/debug"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Deps is what osapi xbuild uses.
type Deps struct {
	// FS is the file system of this computer: the checkout of osapi, the
	// copy of its module, the UI and the binary.
	FS avfs.VFS
	// Run runs the command name with args and the variables of env added to
	// the environment of this process, and returns its standard output, as
	// Run of this package does.
	Run func(ctx context.Context, env []string, name string, args ...string) ([]byte, error)
	// RunBare runs the command name with args with only the variables of
	// env, as RunBare of this package does. xbuild runs the binary that it
	// built with it, which has the code of each extension.
	RunBare func(ctx context.Context, env []string, name string, args ...string) ([]byte, error)
	// Get downloads url.
	Get func(ctx context.Context, url string) ([]byte, error)
	// Verify passes when the release workflow of osapi attested data, the
	// file name of the release of version, as osapi cluster apply checks a
	// release: cluster.Verify.
	Verify func(ctx context.Context, version string, name string, data []byte) error
	// Getenv reads a variable of the environment, such as GOFIPS140.
	Getenv func(key string) string
	// Version is the release version of this osapi, such as v1.2.0, or ""
	// for a development build, which go get cannot fetch.
	Version string
	// FIPS is the GOFIPS140 of the build of this osapi, from its build info,
	// or "" when it has none.
	FIPS string
	// BuildInfo reads the build information of a binary:
	// debug/buildinfo.Read.
	BuildInfo func(r io.ReaderAt) (*debug.BuildInfo, error)
	// Sign asks the controller of the config of the CLI to sign the build
	// with the SHA-256 sha256 and the modules that xbuild built in, with the
	// declared powers of each extension.
	Sign func(
		ctx context.Context,
		sha256 string,
		modules []types.BuildModule,
		parts []types.ExtensionPart,
	) (types.BuildSignature, error)
	// Tracer starts the tracer of the command, and gives the function that
	// flushes its spans.
	Tracer func(ctx context.Context, name string) (func(context.Context) error, error)
}
