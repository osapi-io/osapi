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
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// Output is what a call or a step gave: its standard output and standard
// error, at most MaxOutput bytes together, and its exit code. Truncated is
// true when it wrote more, which the broker dropped.
type Output struct {
	Stdout    string
	Stderr    string
	Exit      int
	Truncated bool
}

// RunCommand runs argv with stdin and no environment, and keeps at most
// MaxOutput bytes of its standard output and its standard error together.
// It is the Runner of the broker.
//
// The streams of argv are Unix sockets, not pipes. The broker runs
// systemd-run --pipe, which passes its streams to systemd. systemd 257, as
// on Fedora 42 and openSUSE, closes the connection when a service passes it
// a pipe, and systemd-run fails with "Connection reset by peer". A socket
// passes on each version.
func RunCommand(
	ctx context.Context,
	argv []string,
	stdin string,
) (Output, error) {
	var parent, child [3]*os.File
	for i := range parent {
		p, c, err := socketPair()
		if err != nil {
			closeFiles(parent[:i]...)
			closeFiles(child[:i]...)

			return Output{}, err
		}
		parent[i], child[i] = p, c
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = []string{}
	cmd.Dir = "/"
	cmd.Stdin, cmd.Stdout, cmd.Stderr = child[0], child[1], child[2]
	err := cmd.Start()
	closeFiles(child[:]...)
	if err != nil {
		closeFiles(parent[:]...)

		return Output{}, err
	}
	go func() {
		_, _ = io.WriteString(parent[0], stdin)
		_ = parent[0].Close()
	}()
	room := &budget{left: MaxOutput}
	stdout, stderr := &limited{room: room}, &limited{room: room}
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = io.Copy(stdout, parent[1]) })
	wg.Go(func() { _, _ = io.Copy(stderr, parent[2]) })
	err = cmd.Wait()
	// A process that argv started can hold the streams after argv ends.
	// The broker keeps what it wrote in readGrace, then closes them.
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(readGrace):
	}
	closeFiles(parent[1], parent[2])
	<-done
	out := Output{Stdout: stdout.String(), Stderr: stderr.String(), Truncated: room.over}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		out.Exit = exit.ExitCode()

		return out, nil
	}

	return out, err
}

// readGrace is how long RunCommand reads the streams of a command after
// the command ends.
var readGrace = 2 * time.Second

// socketPair is a connected pair of Unix sockets, as files: the end of the
// broker, and the end of the command. Neither goes to a command that
// os/exec does not give it.
func socketPair() (*os.File, *os.File, error) {
	fds, err := sysSocketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		return nil, nil, err
	}
	unix.CloseOnExec(fds[0])
	unix.CloseOnExec(fds[1])
	// The end of the broker does not block, so the poller of Go reads it,
	// and a close stops a read.
	_ = unix.SetNonblock(fds[0], true)

	return os.NewFile(uintptr(fds[0]), "broker"), os.NewFile(uintptr(fds[1]), "command"), nil
}

// sysSocketpair is the system call that socketPair makes.
var sysSocketpair = unix.Socketpair

// closeFiles closes each file.
func closeFiles(
	files ...*os.File,
) {
	for _, f := range files {
		_ = f.Close()
	}
}

// budget is the room that the standard output and the standard error of
// one run share, and whether a write did not fit.
type budget struct {
	mu   sync.Mutex
	left int
	over bool
}

// limited keeps what fits in its budget, and drops the rest. It holds its
// buffer in a field, not embedded: an embedded bytes.Buffer would give it
// ReadFrom, which io.Copy calls in place of Write, and the limit would not
// apply.
type limited struct {
	room *budget
	buf  bytes.Buffer
}

// Write keeps what fits in the budget.
func (l *limited) Write(
	p []byte,
) (int, error) {
	l.room.mu.Lock()
	defer l.room.mu.Unlock()
	n := min(l.room.left, len(p))
	l.buf.Write(p[:n])
	l.room.left -= n
	if n < len(p) {
		l.room.over = true
	}

	return len(p), nil
}

// String is what it kept.
func (l *limited) String() string {
	return l.buf.String()
}

var _ io.Writer = (*limited)(nil)
