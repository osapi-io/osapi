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

package cmd

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/internal/sshexec"
)

// sshTimeout bounds the connection to a host and its handshake.
const sshTimeout = 30 * time.Second

// clusterDeps are the Deps of osapi cluster apply: SSH to the hosts of the
// file, with the known_hosts of the user.
func clusterDeps() cluster.Deps {
	home, _ := os.UserHomeDir()

	return cluster.Deps{
		FS:   appFs,
		Home: home,
		Dial: func(
			ctx context.Context,
			address string,
			user string,
			key []byte,
		) (cluster.Shell, error) {
			return sshexec.Dial(ctx, address, user, key,
				filepath.Join(home, ".ssh", "known_hosts"), sshTimeout)
		},
		Binary:   os.Executable,
		Version:  appVersion(),
		Commit:   commit,
		Platform: runtime.GOOS + "/" + runtime.GOARCH,
		Tracer:   startTracer,
	}
}
