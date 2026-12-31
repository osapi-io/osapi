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

package privileged

import (
	"log/slog"
	"os"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/osapi-io/gohai/pkg/gohai/family"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/exec"
	"github.com/osapi-io/osapi/internal/provider/localstate"
)

// getIdentity reads the machine ID and the hostname of this host. Tests
// swap it.
var getIdentity = identity.GetIdentity

// localStateBucket is the bucket of the local state of the files that
// LocalHost writes, in localstate.Dir.
const localStateBucket = "file-state"

// LocalHost is this host for a command that runs as root before a broker
// exists, such as osapi install. It has no Root, and its Escalator is Local,
// which runs each privileged step in this process. The state of each file
// that it writes goes in the local state, as no NATS runs yet, under the
// machine ID of this host, which a rename does not change. It reads the
// machine ID one time, and a host whose machine ID it cannot read is the
// error: the records of the files need the key.
func LocalHost(
	log *slog.Logger,
	execTimeout time.Duration,
) (host.Host, error) {
	fs := osfs.NewWithNoIdm()
	//nolint:errcheck // a host with no name gives ""
	hostname := func() string { name, _ := os.Hostname(); return name }
	// The name of the kernel, so the read of the identity runs no
	// hostname: the step compare of install runs no program (ADR 0069).
	ident, err := getIdentity(fs, hostname())
	if err != nil {
		return host.Host{}, err
	}
	h := host.Host{
		Platform:        behavior.PlatformName(family.Detect()),
		Hostname:        hostname,
		MachineID:       func() string { return ident.MachineID },
		Logger:          log,
		FS:              fs,
		Exec:            exec.New(log, execTimeout),
		FileState:       localstate.New(fs, localstate.Dir),
		FileStateBucket: localStateBucket,
		Now:             time.Now,
	}
	h.Escalator = Local{Host: h}

	return h, nil
}
