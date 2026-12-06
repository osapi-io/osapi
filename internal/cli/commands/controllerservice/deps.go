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

package controllerservice

import (
	"context"

	"github.com/avfs/avfs"
)

// Deps is what install and uninstall use: the file system, the platform, the
// user that runs the command, this binary, a command runner and one that
// gives the output, the config file, controller.pki.key_dir, the key
// directory of the NATS server of this host, how to wait for a file, and how
// to make a directory and read and write a file through descriptors, in a
// directory that a component writes.
type Deps struct {
	FS         avfs.VFS
	GOOS       string
	EUID       func() int
	Binary     func() (string, error)
	Run        func(ctx context.Context, name string, args ...string) error
	Output     func(ctx context.Context, name string, args ...string) (string, error)
	ConfigFile string
	KeyDir     string
	NATSKeyDir string
	Wait       func(ctx context.Context, file string) bool
	MakeDir    func(ctx context.Context, dir string, mode uint32, uid int, gid int) error
	ReadFile   func(ctx context.Context, dir string, name string) ([]byte, error)
	WriteFile  func(
		ctx context.Context,
		dir string,
		name string,
		data []byte,
		mode uint32,
		uid int,
		gid int,
	) error
}
