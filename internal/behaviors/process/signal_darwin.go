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

//go:build darwin

package process

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// sendSignal reads the process with the KERN_PROC_PID sysctl and makes the
// checks, reads its start time again just before kill(2), and refuses when
// it changed. macOS has no pidfd: a short window stays between the second
// read and kill(2), in which a new process can get the PID.
func sendSignal(
	pid int,
	sig syscall.Signal,
) error {
	first, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return fmt.Errorf("read process %d: %w", pid, err)
	}
	if err := checkDarwin(pid); err != nil {
		return err
	}
	again, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return fmt.Errorf("read process %d: %w", pid, err)
	}
	if again.Proc.P_starttime != first.Proc.P_starttime {
		return fmt.Errorf("process %d is a new process: %w", pid, ErrRefused)
	}
	if err := unix.Kill(pid, sig); err != nil {
		return fmt.Errorf("signal process %d: %w", pid, err)
	}

	return nil
}

// checkDarwin refuses a process of osapi, whose program is the program of
// this process, as the KERN_PROCARGS2 sysctl names it.
func checkDarwin(
	pid int,
) error {
	args, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(args) < 5 {
		// A process of another user can hide its arguments; it is not osapi
		// then, which runs as root or as the agent's user.
		return nil
	}
	exe, _, _ := bytes.Cut(args[4:], []byte{0})
	self, err := os.Executable()
	if err != nil {
		return nil
	}
	a, errA := filepath.EvalSymlinks(string(exe))
	b, errB := filepath.EvalSymlinks(self)
	if errA == nil && errB == nil && a == b {
		return fmt.Errorf("process %d is osapi: %w", pid, ErrRefused)
	}

	return nil
}
