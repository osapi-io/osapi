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

package packages

import (
	"context"
	"fmt"
	"strings"

	"github.com/osapi-io/osapi/internal/behavior/host"
)

// zypperLocked is the exit code of zypper when another process holds the
// lock of libzypp: ZYPPER_EXIT_ZYPP_LOCKED.
const zypperLocked = 7

// dnfLocked is the text that dnf prints when another process holds the rpm
// transaction lock. dnf then exits 1, as for each other failure.
const dnfLocked = "Failed to obtain rpm transaction lock"

// RunManager runs program, a package manager, as root with args. zypper and
// dnf do not wait for a lock that another process holds, and the call of
// the API does not wait longer than its job timeout. Thus a package manager
// that is busy fails at once, with an error that names it and says so.
func RunManager(
	ctx context.Context,
	exec host.Exec,
	program string,
	args []string,
) error {
	stdout, stderr, code, err := exec.RunPrivilegedCmdFull(ctx, program, args, "")
	if err != nil {
		return err
	}
	out := strings.TrimSpace(stdout + stderr)
	switch {
	case code == 0:
		return nil
	case program == "zypper" && code == zypperLocked,
		program == "dnf" && strings.Contains(out, dnfLocked):
		return fmt.Errorf("%s is busy: another process holds the lock of the package "+
			"manager, try again when it is done: %s", program, out)
	}

	return fmt.Errorf("command %s failed with exit code %d: %s", program, code, out)
}
