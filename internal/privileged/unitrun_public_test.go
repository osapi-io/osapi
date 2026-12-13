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

package privileged_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/privileged"
)

type UnitRunPublicTestSuite struct {
	suite.Suite
}

func TestUnitRunPublicTestSuite(t *testing.T) {
	suite.Run(t, new(UnitRunPublicTestSuite))
}

// TestUnitRun: the unit reads its standard input from a file and writes
// its standard output and error to files, which the broker reads and
// removes.
func (s *UnitRunPublicTestSuite) TestUnitRun() {
	argv := privileged.UnitArgv("osapi-privileged-x-1-1.service", []string{"NoNewPrivileges=yes"},
		[]string{"/usr/bin/cat"})

	tests := []struct {
		name    string
		argv    []string
		noDir   bool
		missing bool
		// before gets the path of the standard output before the run.
		before func(out string)
		// run is what systemd does: it gets the paths of the three files,
		// a function that gives the watch of the broker one tick, and a
		// channel that closes when the broker stops the unit.
		run func(in, out, errOut string, tick func(), stopped <-chan struct{}) (privileged.Output, error)
		// tickAfterRun gives the watch a tick after run returned.
		tickAfterRun bool
		wantStops    int
		// stopErr is the error of the stop of the broker.
		stopErr error
		want    privileged.Output
		wantErr string
	}{
		{
			name: "when the unit runs, its output is the files",
			argv: argv,
			run: func(in, out, errOut string, _ func(), _ <-chan struct{}) (privileged.Output, error) {
				data, err := os.ReadFile(in)
				s.Require().NoError(err)
				s.Require().NoError(os.WriteFile(out, data, 0o600))
				s.Require().NoError(os.WriteFile(errOut, []byte("e\n"), 0o600))

				return privileged.Output{Exit: 3}, nil
			},
			want: privileged.Output{Stdout: "the input", Stderr: "e\n", Exit: 3},
		},
		{
			name: "when the unit does not start, the output is what the broker says",
			argv: argv,
			run: func(_, _, _ string, _ func(), _ <-chan struct{}) (privileged.Output, error) {
				return privileged.Output{
					Stderr: "Failed to start transient service unit\n",
					Exit:   1,
				}, nil
			},
			want: privileged.Output{Stderr: "Failed to start transient service unit\n", Exit: 1},
		},
		{
			name: "when the unit writes no standard error, it has only the output",
			argv: argv,
			run: func(_, out, _ string, _ func(), _ <-chan struct{}) (privileged.Output, error) {
				s.Require().NoError(os.WriteFile(out, []byte("o"), 0o600))

				return privileged.Output{}, nil
			},
			want: privileged.Output{Stdout: "o"},
		},
		{
			name:   "when an output file holds old output, the broker empties it first",
			argv:   argv,
			before: func(out string) { s.Require().NoError(os.WriteFile(out, []byte("old"), 0o600)) },
			run: func(_, _, _ string, _ func(), _ <-chan struct{}) (privileged.Output, error) {
				return privileged.Output{}, nil
			},
			want: privileged.Output{},
		},
		{
			name:         "when the unit ended with more than the limit, it is cut and not stopped",
			argv:         argv,
			tickAfterRun: true,
			run: func(_, out, _ string, _ func(), _ <-chan struct{}) (privileged.Output, error) {
				s.Require().
					NoError(os.WriteFile(out, []byte(strings.Repeat("x", privileged.MaxOutput+5)), 0o600))

				return privileged.Output{}, nil
			},
			want: privileged.Output{
				Stdout:    strings.Repeat("x", privileged.MaxOutput),
				Truncated: true,
			},
		},
		{
			name: "when the unit writes more than the limit while it runs, the broker stops it",
			argv: argv,
			run: func(_, out, _ string, tick func(), stopped <-chan struct{}) (privileged.Output, error) {
				s.Require().
					NoError(os.WriteFile(out, []byte(strings.Repeat("x", privileged.MaxOutput+1)), 0o600))
				tick()
				<-stopped

				return privileged.Output{Exit: 143}, nil
			},
			wantStops: 1,
			want: privileged.Output{
				Stdout: strings.Repeat("x", privileged.MaxOutput), Exit: 143, Truncated: true,
			},
		},
		{
			name: "when the broker cannot stop a unit that writes more than the limit, the run fails",
			argv: argv,
			run: func(_, out, _ string, tick func(), stopped <-chan struct{}) (privileged.Output, error) {
				s.Require().
					NoError(os.WriteFile(out, []byte(strings.Repeat("x", privileged.MaxOutput+1)), 0o600))
				tick()
				<-stopped

				return privileged.Output{}, nil
			},
			stopErr:   errors.New("no kill"),
			wantStops: 1,
			wantErr:   "could not stop it: no kill",
		},
		{
			name: "when the unit writes less than the limit while it runs, the broker leaves it",
			argv: argv,
			run: func(_, out, _ string, tick func(), _ <-chan struct{}) (privileged.Output, error) {
				s.Require().NoError(os.WriteFile(out, []byte("small"), 0o600))
				tick()
				tick()

				return privileged.Output{}, nil
			},
			want: privileged.Output{Stdout: "small"},
		},
		{
			name: "when the output cannot be read, it fails",
			argv: argv,
			run: func(_, out, _ string, _ func(), _ <-chan struct{}) (privileged.Output, error) {
				_ = os.Remove(out)
				s.Require().NoError(os.Mkdir(out, 0o700))

				return privileged.Output{}, nil
			},
			wantErr: "is a directory",
		},
		{
			name: "when an output file is gone, the watch sees no output and the read fails",
			argv: argv,
			run: func(_, out, _ string, tick func(), _ <-chan struct{}) (privileged.Output, error) {
				_ = os.Remove(out)
				tick()

				return privileged.Output{}, nil
			},
			wantErr: "no such file or directory",
		},
		{
			name: "when systemd cannot start the unit, it fails",
			argv: argv,
			run: func(_, _, _ string, _ func(), _ <-chan struct{}) (privileged.Output, error) {
				return privileged.Output{}, errors.New("no systemd")
			},
			wantErr: "no systemd",
		},
		{
			name:    "when the command line names no unit, it refuses it",
			argv:    []string{"/usr/bin/cat"},
			wantErr: "the broker runs only a transient unit",
		},
		{
			name:    "when the broker has no runtime directory, it refuses the run",
			argv:    argv,
			noDir:   true,
			wantErr: "the broker runs only a transient unit",
		},
		{
			name:    "when the standard input cannot be written, it fails",
			argv:    argv,
			missing: true,
			wantErr: "the standard input of osapi-privileged-x-1-1.service",
		},
		{
			name:    "when an output file cannot be emptied, it fails",
			argv:    argv,
			before:  func(out string) { s.Require().NoError(os.Mkdir(out, 0o700)) },
			wantErr: "the output of osapi-privileged-x-1-1.service",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			dir := s.T().TempDir()
			runDir := dir
			if tt.noDir {
				runDir = ""
			}
			if tt.missing {
				runDir = filepath.Join(dir, "none")
			}
			base := filepath.Join(dir, "osapi-privileged-x-1-1")
			if tt.before != nil {
				tt.before(base + ".out")
			}
			// The watch gets a tick only from the test, so no row depends
			// on timing.
			ticks := make(chan time.Time)
			tick := func() { ticks <- time.Time{} }
			after := func() {}
			if tt.tickAfterRun {
				after = tick
			}
			privileged.SetWatch(ticks, after)
			stopped := make(chan struct{})
			var stops []string
			stop := func(unit string) error {
				stops = append(stops, unit)
				close(stopped)

				return tt.stopErr
			}
			var got []string
			run := privileged.UnitRun(runDir, func(
				_ context.Context,
				argv []string,
				stdin string,
			) (privileged.Output, error) {
				got = argv
				s.Empty(stdin)

				return tt.run(base+".in", base+".out", base+".err", tick, stopped)
			}, stop)

			out, err := run(context.Background(), tt.argv, "the input")

			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
			} else {
				s.Require().NoError(err)
				s.Equal(tt.want, out)
			}
			if got != nil {
				end := slices.Index(got, "--")
				s.Equal([]string{
					"--property=StandardInput=file:" + base + ".in",
					"--property=StandardOutput=file:" + base + ".out",
					"--property=StandardError=file:" + base + ".err",
				}, got[end-3:end])
			}
			s.Len(stops, tt.wantStops)
			for _, ext := range []string{".in", ".err"} {
				s.NoFileExists(base + ext)
			}
		})
	}
}

// TestWatchTicks: outside a test, the watch ticks every 100 ms until it
// stops, and the hook after the run does nothing.
func (s *UnitRunPublicTestSuite) TestWatchTicks() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "outside a test, the watch ticks until it stops, and the hook after the run does nothing",
			validateFunc: func() {
				ticks, stop := privileged.WatchTicks()
				defer stop()
				privileged.AfterRun()

				select {
				case <-ticks:
				case <-time.After(5 * time.Second):
					s.Fail("no tick")
				}
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *UnitRunPublicTestSuite) TearDownSubTest() {
	privileged.ResetWatch()
}
