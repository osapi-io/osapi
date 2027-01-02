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

package installcmd

import (
	"context"
	"io"
	"runtime/debug"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behaviors/install"
)

// Deps is what osapi install and osapi uninstall use.
type Deps struct {
	// EUID is the user ID that the process runs as.
	EUID func() int
	// Binary is the path of this binary, which the units run.
	Binary func() (string, error)
	// Provider is the provider of the install behavior on this host, built
	// to run each step in this process. It is an error on a platform that
	// the behavior does not support.
	Provider func() (install.Provider, error)
	// Exists reports whether the host has the file at path.
	Exists func(path string) bool
	// Join makes a join token of one use for the agent of this host, with
	// the config of the controller that the install wrote, and gives its
	// join string.
	Join func(ctx context.Context) (string, error)
	// UI is where a person opens the UI of the controller of this host.
	UI func() string
	// Hostname is the name of this host, the target of the entry of an
	// uninstall.
	Hostname func() (string, error)
	// Audit writes an entry to the audit log of the controller, with the
	// config of the controller that the install wrote.
	Audit func(ctx context.Context, e audit.Entry) error
	// ReadFile reads the file at path: this binary, its signature, the
	// sums of the last install and the controller keys of the host.
	ReadFile func(path string) ([]byte, error)
	// BuildInfo reads the build information of a binary:
	// debug/buildinfo.Read.
	BuildInfo func(r io.ReaderAt) (*debug.BuildInfo, error)
	// FS is the file system of this host, where the install keeps the audit
	// entries of its migrations that the audit log did not take, and the
	// setting of a development build.
	FS avfs.VFS
	// Release is nil when data is the binary of the release of this osapi
	// for this platform, whose attestation the release workflow of osapi
	// signed, as osapi cluster apply checks a release.
	Release func(ctx context.Context, data []byte) error
}
