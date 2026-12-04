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

package exec

import (
	"syscall"
	"time"
)

// SetExecutor replaces the CommandExecutor on an Exec instance.
// Used by tests to inject a mock executor.
func SetExecutor(
	e *Exec,
	executor CommandExecutor,
) {
	e.executor = executor
}

// ExportStartSpan exposes startSpan for testing.
var ExportStartSpan = startSpan

// SetSudoProgram replaces the program that RunPrivilegedCmdFull runs a
// command through, and returns a function that puts it back.
func SetSudoProgram(
	name string,
) func() {
	old := sudoProgram
	sudoProgram = name

	return func() { sudoProgram = old }
}

// SetKillGroup replaces the function that kills a command's process group
// and the wait for its output after that, and returns a function that puts
// both back.
func SetKillGroup(
	kill func(pid int, sig syscall.Signal) error,
	delay time.Duration,
) func() {
	oldKill, oldDelay := killGroup, waitDelay
	killGroup, waitDelay = kill, delay

	return func() { killGroup, waitDelay = oldKill, oldDelay }
}

// NewOutput returns the writer of a command's output, which keeps the first
// max bytes and counts the rest.
func NewOutput(
	maxBytes int,
) interface {
	Write(p []byte) (int, error)
	String() string
} {
	return &output{max: maxBytes}
}
