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

package audittest_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
)

type PendingPublicTestSuite struct {
	suite.Suite
}

func (s *PendingPublicTestSuite) TestPending() {
	tests := []struct {
		name string
		// setup is the pending file in dir.
		setup        func(dir string) string
		validateFunc func(entries []audit.Entry, err error)
	}{
		{
			name: "when audit.Pending kept two entries, they are read",
			setup: func(dir string) string {
				p := audit.Pending{Dir: dir, User: "nats", Log: slog.New(slog.DiscardHandler)}
				for _, name := range []string{"api.crt", "jetstream.key"} {
					s.Require().NoError(p.Make(context.Background(), "test.create",
						filepath.Join(dir, name), "cert.create", name, "file="+name,
						func(context.Context) error { return nil }))
				}
				return p.File()
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.Require().NoError(err)
				s.Require().Len(entries, 2)
				s.Equal("api.crt", entries[0].Target)
				s.Equal("nats", entries[1].User)
			},
		},
		{
			name: "when there is no file, it is the error",
			setup: func(dir string) string {
				return filepath.Join(dir, "audit.pending")
			},
			validateFunc: func(_ []audit.Entry, err error) {
				s.ErrorIs(err, os.ErrNotExist)
			},
		},
		{
			name: "when the file does not parse, it is the error",
			setup: func(dir string) string {
				file := filepath.Join(dir, "audit.pending")
				s.Require().NoError(os.WriteFile(file, []byte("{"), 0o600))
				return file
			},
			validateFunc: func(_ []audit.Entry, err error) {
				s.ErrorContains(err, "read ")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(audittest.Pending(tc.setup(s.T().TempDir())))
		})
	}
}

func TestPendingPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(PendingPublicTestSuite))
}
