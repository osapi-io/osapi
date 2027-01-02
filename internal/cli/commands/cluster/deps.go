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

package cluster

import (
	"context"
	"io"
	"net/http"
	"runtime/debug"

	"github.com/avfs/avfs"
	"github.com/sigstore/sigstore-go/pkg/root"
	"golang.org/x/crypto/ssh/agent"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/sshexec"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// Deps is what the commands of the cluster group use. The CLI gives it with
// command.Provide in cmd/commands.go; a test gives fakes.
type Deps struct {
	// FS reads the cluster file, the private key and this binary, and writes
	// the config of the CLI.
	FS avfs.VFS
	// File is the config file that -f names, which the root reads. The
	// default cluster file is in its directory.
	File func() string
	// Home is the home directory of the user, for a path that starts with ~/.
	Home func() (string, error)
	// Dial connects to address as user, with key, a PEM, and the keys of
	// the SSH agent ag when it is not nil, over SSH, through each jump host
	// of via. The key of the host, and of each jump host, must be in
	// ~/.ssh/known_hosts.
	Dial func(
		ctx context.Context,
		address string,
		user string,
		key []byte,
		ag agent.Agent,
		via ...sshexec.Hop,
	) (Shell, error)
	// Agent connects to the SSH agent at SSH_AUTH_SOCK, nil when it names
	// none, and gives what ends the connection.
	Agent func() (agent.Agent, func() error)
	// Binary is the path of this binary.
	Binary func() (string, error)
	// Version is the version of this binary, whose release has the binary
	// of another platform.
	Version string
	// Extensions gives the names of the extensions of this binary, which
	// osapi xbuild built. A release has none, so the run downloads no
	// release for a binary with extensions.
	Extensions func() []string
	// Platform is the OS and the CPU of this binary, such as linux/amd64.
	Platform string
	// Get downloads the file at url, such as a binary of a release.
	Get func(ctx context.Context, url string) ([]byte, error)
	// TrustedRoot reads the trusted root of Sigstore, the public keys that
	// the attestations of a release are checked with, over TUF from url. It
	// keeps no copy.
	TrustedRoot func(ctx context.Context, url string) (root.TrustedMaterial, error)
	// BuildInfo reads the build information of a binary:
	// debug/buildinfo.Read. A signature of the binary names each module that
	// osapi xbuild built in.
	BuildInfo func(r io.ReaderAt) (*debug.BuildInfo, error)
	// Client is the SDK client of the controller at url, with token, over
	// t, which trusts the certificate that the host of the controller
	// reports.
	Client func(url string, token string, t http.RoundTripper) *client.Client
	// Audit keeps the audit entry of a run on this computer, until a run
	// gives it to the controller of its cluster: Keep, in production.
	Audit func(ctx context.Context, e audit.Entry) error
	// Migrations are the migrations of this build, whose state on a host
	// the install of apply reads from the ledger of the host when the
	// install fails, and for the audit entries of a host with no controller.
	Migrations func() []*migration.Migration
	// Hostname is the name of this computer, which the entry of a run names.
	Hostname func() (string, error)
	// Tracer starts the tracer of the service name, and returns what stops
	// it.
	Tracer func(ctx context.Context, name string) (func(context.Context) error, error)
	// Controller is the client of the controller of the config of the CLI,
	// as osapi client has it, which osapi cluster status reads.
	Controller func(ctx context.Context) (*client.Client, error)
	// Live is the live view of the command title, which shows its phases,
	// its hosts and its rollout while it runs: cli.NewLive on the standard
	// output, in production. With none, the command shows only its output.
	Live func(title string) *cli.Live
}

// live is the live view of the command title, or nil with no Live.
func (d Deps) live(
	title string,
) *cli.Live {
	if d.Live == nil {
		return nil
	}

	return d.Live(title)
}

// Shell is one connection to a host over SSH. *sshexec.Client is one.
type Shell interface {
	// Run runs cmd, with stdin when it is not nil, and gives its output
	// and its exit code.
	Run(ctx context.Context, cmd string, stdin []byte) (sshexec.Result, error)
	// Close ends the connection.
	Close() error
}
