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
	"slices"
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// zypperLocked is the exit code of zypper when another process holds the
// lock of libzypp: ZYPPER_EXIT_ZYPP_LOCKED.
const zypperLocked = 7

// dnfLocked is the text that dnf prints when another process holds the rpm
// transaction lock. dnf then exits 1, as for each other failure.
const dnfLocked = "Failed to obtain rpm transaction lock"

// aptStale is what apt-get install prints when its package index does not have
// the package or the version, or has a file that the mirror does not have now.
var aptStale = []string{
	"Unable to locate package", "has no installation candidate", "was not found",
	"Unable to fetch some archives",
}

// RunManager runs program, a package manager, as root with args. zypper and
// dnf do not wait for a lock that another process holds, and the call of
// the API does not wait longer than its job timeout. Thus a package manager
// that is busy fails at once, with an error that names it and says so. The
// error of an apt-get install that an old index can cause says how to refresh
// the index.
func RunManager(
	ctx context.Context,
	exec behavior.Exec,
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
	case program == "apt-get" && slices.Contains(args, cmdInstall) && slices.ContainsFunc(aptStale,
		func(text string) bool { return strings.Contains(out, text) }):
		return fmt.Errorf("the package index of the host does not have it or is old: refresh "+
			"the index with osapi client node package updates update, then try again: "+
			"command %s failed with exit code %d: %s", program, code, out)
	}

	return fmt.Errorf("command %s failed with exit code %d: %s", program, code, out)
}
