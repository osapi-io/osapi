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

package agentservice

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

const (
	// pingKey is the parameter of the kernel that gives an ICMP datagram
	// socket to each group in its range. The agent pings on such a socket.
	pingKey = "net.ipv4.ping_group_range"
	// pingProc is the current value of pingKey.
	pingProc = "/proc/sys/net/ipv4/ping_group_range"
	// PingFile is the file of pingKey that install writes on Linux.
	PingFile = "/etc/sysctl.d/60-osapi-ping.conf"
	// pingBefore starts the line of PingFile that keeps the range from
	// before install, which uninstall puts back.
	pingBefore = "# Before: "
)

// pingRange puts the group of the agent in the range of pingKey, so that
// the agent pings with no root. When the range holds the group, it changes
// nothing. Else it writes PingFile with the smallest range that holds the
// current range and the group, and applies it. It never makes a range
// smaller. The kernel default, "1 0", holds no group: Ubuntu keeps it,
// and the 50-default.conf of systemd sets "0 2147483647" on the others.
func pingRange(
	ctx context.Context,
	d Deps,
	p platform,
) error {
	gid, err := idOf(ctx, d, "id", "-g", p.user)
	if err != nil {
		return err
	}
	data, err := d.FS.ReadFile(pingProc)
	if err != nil {
		return fmt.Errorf("read %s: %w", pingProc, err)
	}
	lo, hi, err := parseRange(string(data))
	if err != nil {
		return fmt.Errorf("%s: %w", pingProc, err)
	}
	if lo <= gid && gid <= hi {
		return nil
	}
	newLo, newHi := gid, gid
	if lo <= hi {
		newLo, newHi = min(lo, gid), max(hi, gid)
	}
	body := fmt.Sprintf("# %s\n# The agent pings on an ICMP datagram socket, which the kernel "+
		"gives\n# only to a group in this range. osapi agent service uninstall "+
		"removes\n# this file and puts back the range from before.\n%s%d %d\n%s = %d %d\n",
		header[0], pingBefore, lo, hi, pingKey, newLo, newHi)
	if err := writeFile(d, PingFile, []byte(body), 0o644); err != nil {
		return err
	}
	if err := d.Run(ctx, "sysctl", "-p", PingFile); err != nil {
		return fmt.Errorf("sysctl -p %s: %w", PingFile, err)
	}

	return nil
}

// unpingRange removes PingFile, puts back the range from before install,
// and applies the files of sysctl again, so that a file of the host wins.
// With no PingFile, it does nothing. removed is PingFile when it removed
// it.
func unpingRange(
	ctx context.Context,
	d Deps,
) (removed string, err error) {
	data, err := d.FS.ReadFile(PingFile)
	if err != nil {
		return "", nil
	}
	if err := d.FS.Remove(PingFile); err != nil {
		return "", fmt.Errorf("remove %s: %w", PingFile, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		before, ok := strings.CutPrefix(line, pingBefore)
		if !ok {
			continue
		}
		if lo, hi, err := parseRange(before); err == nil {
			if err := d.Run(ctx, "sysctl", "-w",
				fmt.Sprintf("%s=%d %d", pingKey, lo, hi)); err != nil {
				return PingFile, fmt.Errorf("sysctl -w %s: %w", pingKey, err)
			}
		}
	}
	if err := d.Run(ctx, "sysctl", "--system"); err != nil {
		return PingFile, fmt.Errorf("sysctl --system: %w", err)
	}

	return PingFile, nil
}

// parseRange reads a range of pingKey, two group IDs, such as "0\t2147483647".
func parseRange(
	s string,
) (int, int, error) {
	f := strings.Fields(s)
	if len(f) != 2 {
		return 0, 0, fmt.Errorf("%q is not a range of two group IDs", strings.TrimSpace(s))
	}
	lo, err1 := strconv.Atoi(f[0])
	hi, err2 := strconv.Atoi(f[1])
	if err1 != nil || err2 != nil {
		return 0, 0, fmt.Errorf("%q is not a range of two group IDs", strings.TrimSpace(s))
	}

	return lo, hi, nil
}
