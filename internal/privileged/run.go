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
	"os/exec"
	"strings"
	"sync"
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
func RunCommand(
	ctx context.Context,
	argv []string,
	stdin string,
) (Output, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = []string{}
	cmd.Dir = "/"
	cmd.Stdin = strings.NewReader(stdin)
	room := &budget{left: MaxOutput}
	stdout, stderr := &limited{room: room}, &limited{room: room}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	out := Output{Stdout: stdout.String(), Stderr: stderr.String(), Truncated: room.over}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		out.Exit = exit.ExitCode()

		return out, nil
	}

	return out, err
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
