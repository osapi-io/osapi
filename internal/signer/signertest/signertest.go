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

// Package signertest starts a signer for a test, on a socket of its own, so
// that a test of the controller asks a real signer for its keys.
package signertest

import (
	"context"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/require"

	"github.com/osapi-io/osapi/internal/signer"
)

// timeout bounds one request of a test.
const timeout = 5 * time.Second

// Start starts a signer for t that holds its keys in dir, on a socket of its
// own, and gives the socket. The signer stops when t ends.
func Start(
	t testing.TB,
	dir string,
) string {
	t.Helper()
	vfs := osfs.NewWithNoIdm()
	// A socket path has at most 104 bytes on some hosts, and the directory
	// of a test is longer.
	sockets, err := vfs.MkdirTemp("", "signer")
	require.NoError(t, err)
	//nolint:errcheck // a directory that stays in the temp directory changes no test
	t.Cleanup(func() { _ = vfs.RemoveAll(sockets) })
	socket := filepath.Join(sockets, "signer.sock")
	srv := &signer.Server{
		FS: vfs, Dir: dir, Peer: uint32(os.Getuid()), PeerOf: Self,
		Timeout: timeout, Logger: slog.New(slog.DiscardHandler),
	}
	require.NoError(t, srv.Listen(socket))
	require.NoError(t, srv.Start())
	t.Cleanup(func() { srv.Stop(context.Background()) })

	return socket
}

// Self is the user of this process: the peer of each connection of a test,
// whose controller and signer run in one process, on each platform.
func Self(
	net.Conn,
) (uint32, error) {
	return uint32(os.Getuid()), nil
}
