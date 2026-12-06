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

package process_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/suite"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/behaviors/process"
)

type SignalPublicTestSuite struct {
	suite.Suite
}

func TestSignalPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SignalPublicTestSuite))
}

// TestSendSignal signals a real child through a pidfd, refuses osapi's own
// program, and reaches each answer of the checks through a fake /proc.
func (s *SignalPublicTestSuite) TestSendSignal() {
	open := func(int, int) (int, error) { return 99, nil }
	ok := func(int, unix.Signal, *unix.Siginfo, int) error { return nil }
	tests := []struct {
		name string
		// child signals a child that the test starts, and self signals this
		// process, each through the real kernel. The others use a fake
		// /proc.
		child   bool
		self    bool
		stat    string
		open    func(int, int) (int, error)
		signal  func(int, unix.Signal, *unix.Siginfo, int) error
		wantErr string
	}{
		{name: "when the process is a child of the test", child: true},
		{name: "when the process is osapi's own program", self: true},
		{
			name: "when the process may get the signal",
			stat: "42 (my (proc)) S 1 42 42 0 -1 4194304 0",
		},
		{
			name: "when the process cannot be opened", stat: "x",
			open:    func(int, int) (int, error) { return 0, errors.New("no such process") },
			wantErr: "open process 42",
		},
		{name: "when there is no stat", wantErr: "read process 42"},
		{name: "when the stat is short", stat: "42 (p) S 1", wantErr: "short stat"},
		{
			name: "when the flags are not a number", stat: "42 (p) S 1 42 42 0 -1 x 0",
			wantErr: "invalid syntax",
		},
		{
			name: "when it is a kernel thread", stat: "42 (kworker) S 2 0 0 0 -1 2129984 0",
			wantErr: "kernel thread",
		},
		{
			name: "when the process ended after the open",
			stat: "42 (p) S 1 42 42 0 -1 0 0",
			signal: func(_ int, _ unix.Signal, _ *unix.Siginfo, _ int) error {
				return errors.New("no such process")
			}, wantErr: "process 42: no such process",
		},
		{
			name: "when the signal fails",
			stat: "42 (p) S 1 42 42 0 -1 0 0",
			signal: func(_ int, sig unix.Signal, _ *unix.Siginfo, _ int) error {
				if sig == 0 {
					return nil
				}

				return errors.New("not permitted")
			}, wantErr: "signal process 42: not permitted",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.child || tc.self {
				pid := os.Getpid()
				var cmd *exec.Cmd
				if tc.child {
					cmd = exec.Command("sleep", "30")
					s.Require().NoError(cmd.Start())
					pid = cmd.Process.Pid
				}
				err := process.SendSignal(pid, syscall.SIGTERM)
				if tc.self {
					s.ErrorIs(err, process.ErrRefused)

					return
				}
				s.NoError(err)
				s.Error(cmd.Wait())

				return
			}
			dir := s.T().TempDir()
			s.Require().NoError(os.MkdirAll(filepath.Join(dir, "42"), 0o755))
			if tc.stat != "" {
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "42", "stat"),
					[]byte(tc.stat), 0o644))
			}
			o, sig := open, ok
			if tc.open != nil {
				o = tc.open
			}
			if tc.signal != nil {
				sig = tc.signal
			}
			defer process.SetKernel(dir, o, sig)()
			err := process.SendSignal(42, syscall.SIGTERM)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}
