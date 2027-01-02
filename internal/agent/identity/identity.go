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

package identity

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/avfs/avfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/machineid"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/job"
)

// machineIDTimeout bounds the read of the machine ID. Identity resolution
// runs before the agent starts, with no deadline of its own.
var machineIDTimeout = 10 * time.Second

// getMachineIDFn dispatches to the platform-specific machine ID resolver.
// Overridable in tests via export_test.go.
var getMachineIDFn = defaultGetMachineID

// getAgentHostnameFn reads the name of the host, and is a variable for the
// tests.
var getAgentHostnameFn = job.GetAgentHostname

// osPlatform holds the current platform string. Defaults to runtime.GOOS.
// Overridable in tests via export_test.go to cover all platform branches.
var osPlatform = runtime.GOOS

// defaultGetMachineID reads the machine ID through gohai's machine_id
// collector: /etc/machine-id, then /var/lib/dbus/machine-id, then the DMI
// product UUID. The agent runs on Linux only, and must not start without a
// machine ID, so an empty ID is an error.
func defaultGetMachineID(
	fs avfs.VFS,
) (string, error) {
	if osPlatform != "linux" {
		return "", fmt.Errorf("unsupported platform: %s", osPlatform)
	}
	src := source.Sources{FS: fs}

	ctx, cancel := context.WithTimeout(context.Background(), machineIDTimeout)
	defer cancel()

	info, err := machineid.Key.Collect(ctx, src, nil)
	if err != nil {
		return "", fmt.Errorf("read the machine ID: %w", err)
	}
	if info == nil || strings.TrimSpace(info.ID) == "" {
		return "", fmt.Errorf("read the machine ID: the host has none")
	}

	return strings.TrimSpace(info.ID), nil
}

// GetIdentity resolves the machine identity by reading the machine ID and
// hostname. The agent must refuse to start without a machine ID; this
// function returns an error rather than a fallback value. The machine ID is
// in the form of job.MachineKey, as each key of the machine holds it: thus
// the admitted record, the machine ID that the agent signs and the part of
// each key are the same string. /etc/machine-id is in that form already.
func GetIdentity(
	fs avfs.VFS,
	configHostname string,
) (*Identity, error) {
	machineID, err := getMachineIDFn(fs)
	if err != nil {
		return nil, fmt.Errorf("resolve machine-id: %w", err)
	}

	// When the host gives no name, GetAgentHostname returns "unknown" and an
	// error. The agent starts with that name, because the machine ID is its
	// identity. The log of the start shows the error, and the heartbeat reads
	// the name again and logs each read that fails.
	hostname, err := getAgentHostnameFn(configHostname)

	return &Identity{
		MachineID:   job.MachineKey(machineID),
		Hostname:    hostname,
		HostnameErr: err,
	}, nil
}
