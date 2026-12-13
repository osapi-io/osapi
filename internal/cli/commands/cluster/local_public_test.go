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

package cluster_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
)

type LocalPublicTestSuite struct {
	suite.Suite
}

func TestLocalPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LocalPublicTestSuite))
}

func (s *LocalPublicTestSuite) TestRun() {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name  string
		ctx   context.Context
		cmd   string
		stdin []byte
		// want is the standard output, the standard error and the code.
		want [3]any
		// validateFunc gets the error and the logs of internal/exec.
		validateFunc func(err error, logs string)
	}{
		{
			name: "when the command exits 0, it is its output and code 0",
			ctx:  context.Background(),
			cmd:  "echo out; echo err >&2",
			want: [3]any{"out\n", "err\n", 0},
		},
		{
			name:  "when the command has standard input, it is refused and does not run",
			ctx:   context.Background(),
			cmd:   "cat",
			stdin: []byte("join"),
			want:  [3]any{"", "", 0},
			validateFunc: func(err error, _ string) {
				s.ErrorContains(err, "the shell of this computer takes no standard input")
			},
		},
		{
			// A token is in the output of a command, such as token
			// generate: the logs have the command line, not the output.
			name: "when the command prints a token, the logs do not have it",
			ctx:  context.Background(),
			cmd:  "printf 'tok%s' $((6*7))",
			want: [3]any{"tok42", "", 0},
			validateFunc: func(err error, logs string) {
				s.Require().NoError(err)
				s.Contains(logs, "exec full")
				s.NotContains(logs, "tok42")
			},
		},
		{
			name: "when the command exits with a code, it is the code and no error",
			ctx:  context.Background(),
			cmd:  "exit 3",
			want: [3]any{"", "", 3},
		},
		{
			name: "when the context ended, the command does not run and it is the error",
			ctx:  canceled,
			cmd:  "true",
			want: [3]any{"", "", -1},
			validateFunc: func(err error, _ string) {
				s.ErrorIs(err, context.Canceled)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var logs bytes.Buffer
			sh := cluster.NewLocal(
				slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
			)
			res, err := sh.Run(tc.ctx, tc.cmd, tc.stdin)
			if tc.validateFunc != nil {
				tc.validateFunc(err, logs.String())
			} else {
				s.Require().NoError(err)
			}
			s.Equal(tc.want, [3]any{string(res.Stdout), string(res.Stderr), res.Code})
			s.NoError(sh.Close())
		})
	}
}
