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

//go:build linux

package process

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"golang.org/x/sys/unix"
)

// hostFS is the filesystem of the host, which the package reads and
// writes.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// The calls of the kernel, which the tests replace to reach each failure.
var (
	procDir     = "/proc"
	pidfdOpen   = unix.PidfdOpen
	pidfdSignal = unix.PidfdSendSignal
)

// pfKthread is the flag of a kernel thread in the flags field of
// /proc/<pid>/stat.
const pfKthread = 0x00200000

// sendSignal opens the process with pidfd_open, makes the checks through
// /proc, sees that the descriptor still names a live process, and signals
// through the descriptor. A PID that went to a new process after the open
// fails at the signal, because the descriptor names the old one.
func sendSignal(
	pid int,
	sig syscall.Signal,
) error {
	fd, err := pidfdOpen(pid, 0)
	if err != nil {
		return fmt.Errorf("open process %d: %w", pid, err)
	}
	defer func() { _ = unix.Close(fd) }()
	if err := checkLinux(pid); err != nil {
		return err
	}
	// Signal 0 checks that the process of the descriptor is still alive, so
	// the reads of /proc above read it and not a new process with its PID.
	if err := pidfdSignal(fd, 0, nil, 0); err != nil {
		return fmt.Errorf("process %d: %w", pid, err)
	}
	if err := pidfdSignal(fd, sig, nil, 0); err != nil {
		return fmt.Errorf("signal process %d: %w", pid, err)
	}

	return nil
}

// checkLinux refuses a kernel thread, by the PF_KTHREAD flag and not by its
// name, which a process chooses, and a process of osapi, whose program is
// the program of this process.
func checkLinux(
	pid int,
) error {
	stat, err := avfs.ReadFile(hostFS, fmt.Sprintf("%s/%d/stat", procDir, pid))
	if err != nil {
		return fmt.Errorf("read process %d: %w", pid, err)
	}
	// The name is in parentheses and can hold a space or a parenthesis,
	// thus the fields start after the last one.
	end := strings.LastIndexByte(string(stat), ')')
	fields := strings.Fields(string(stat)[end+1:])
	// fields[0] is the state, field 3 of the line; the flags are field 9.
	if len(fields) < 7 {
		return fmt.Errorf("read process %d: short stat", pid)
	}
	flags, err := strconv.ParseUint(fields[6], 10, 64)
	if err != nil {
		return fmt.Errorf("read process %d: %w", pid, err)
	}
	if flags&pfKthread != 0 {
		return fmt.Errorf("process %d is a kernel thread: %w", pid, ErrRefused)
	}
	exe, err := hostFS.Stat(fmt.Sprintf("%s/%d/exe", procDir, pid))
	if err != nil {
		return nil
	}
	self, err := hostFS.Stat(procDir + "/self/exe")
	if err == nil && os.SameFile(exe, self) {
		return fmt.Errorf("process %d is osapi: %w", pid, ErrRefused)
	}

	return nil
}
