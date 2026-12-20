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

package storekey_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit/audittest"
	"github.com/osapi-io/osapi/internal/bus/storekey"
)

// ownerFS is the file system of the host with the owner of each file. avfs
// gives the owner on Linux only, and a rotation gives the new store the owner
// of the old one.
type ownerFS struct {
	avfs.VFS
}

// owner is the owner of a file, with the IDs of the user of avfs.
type owner struct {
	*avfs.DummyUser
}

func (owner) Nlink() uint64 { return 1 }

// ToSysStat is the owner of the file of info.
func (ownerFS) ToSysStat(
	info fs.FileInfo,
) avfs.SysStater {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return owner{avfs.NewUser("", -1, -1)}
	}

	return owner{avfs.NewUser("", int(st.Uid), int(st.Gid))}
}

type RotatePublicTestSuite struct {
	suite.Suite

	spans    *tracetest.SpanRecorder
	previous trace.TracerProvider
}

func (s *RotatePublicTestSuite) SetupSubTest() {
	s.spans = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
}

func (s *RotatePublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// nth reports a call of fn on the path that path gives as failed, on its nth
// time.
func nth(
	fn avfs.FnVFS,
	path func(dir string) string,
	n int,
) func(dir string) func(avfs.FnVFS, *failfs.FailParam) bool {
	return func(dir string) func(avfs.FnVFS, *failfs.FailParam) bool {
		calls := 0

		return func(got avfs.FnVFS, fp *failfs.FailParam) bool {
			if got != fn || fp.Path != path(dir) {
				return false
			}
			calls++

			return calls == n
		}
	}
}

// The paths of a rotation in the store dir.
func storePath(
	dir string,
) string {
	return filepath.Join(dir, storekey.StreamsDir)
}

func rotPath(
	dir string,
) string {
	return filepath.Join(dir, storekey.RotateDir)
}

func movedPath(
	dir string,
) string {
	return filepath.Join(dir, storekey.RotateDir, storekey.StreamsDir)
}

func keyPath(
	dir string,
) string {
	return filepath.Join(dir, "jetstream.key")
}

// rotation is what a rotation did to the store in dir: its result, its
// error, and each action of the unit, with the error of an action that ran
// on a canceled context.
type rotation struct {
	dir     string
	res     storekey.Result
	err     error
	actions []string
}

func (s *RotatePublicTestSuite) TestRotate() {
	stop, start := storekey.ActionStop, storekey.ActionStart
	jobs := []string{aJob, "job-3", "job-4", "facts-of-web-02"}
	// keyIs checks that key_file has key.
	keyIs := func(r rotation, key string) {
		b, err := os.ReadFile(keyPath(r.dir))
		s.Require().NoError(err)
		s.Equal(key, strings.TrimSpace(string(b)))
	}
	// putBack checks a rotation that failed with want, ran actions, and put
	// back the old key and the old store, on which a job runs, with no
	// rotate/.
	putBack := func(want string, actions ...string) func(rotation) {
		return func(r rotation) {
			s.ErrorContains(r.err, want)
			s.Equal(actions, r.actions)
			keyIs(r, oldKey)
			s.NoDirExists(rotPath(r.dir))
			s.Equal(jobs, runJob(s.T(), storekey.Store{Dir: r.dir, Key: oldKey}))
		}
	}
	// kept checks a rotation whose undo failed with want and ran actions:
	// key_file has key, and the old store stays in rotate/jetstream/ for an
	// admin.
	kept := func(want string, key string, actions ...string) func(rotation) {
		return func(r rotation) {
			s.ErrorContains(r.err, want)
			s.Equal(actions, r.actions)
			keyIs(r, key)
			s.DirExists(movedPath(r.dir))
		}
	}
	tests := []struct {
		name string
		// unitFails reports the run of an action of the unit that fails: 1
		// for its first run.
		unitFails func(action string, run int) bool
		// cancels is the action of the unit whose first run cancels the
		// context of the rotation, as an interrupt of the command does.
		cancels string
		// fsFails makes the file system of the row fail the calls that it
		// reports, for the store in dir.
		fsFails func(dir string) func(avfs.FnVFS, *failfs.FailParam) bool
		// setup changes the store in dir before the rotation.
		setup        func(dir string)
		validateFunc func(r rotation)
	}{
		{
			name: "copies the store with its consumers to the new key, and a job runs",
			validateFunc: func(r rotation) {
				s.Require().NoError(r.err)
				s.Equal([]string{stop, start}, r.actions)
				s.Equal(storekey.ID(newKey), r.res.KeyID)
				s.ElementsMatch([]storekey.Count{
					{Account: account, Stream: "JOBS", Messages: 3, Consumers: 2},
					{Account: account, Stream: "KV_facts", Messages: 3, Consumers: 0},
				}, r.res.Streams)
				names := make([]string, 0, len(s.spans.Ended()))
				for _, sp := range s.spans.Ended() {
					names = append(names, sp.Name())
				}
				s.Subset(names, []string{"nats.jetstream_key.rotate", "nats.stream.copy"})
				keyIs(r, newKey)
				s.NoDirExists(rotPath(r.dir))
				s.Equal(jobs, runJob(s.T(), storekey.Store{Dir: r.dir, Key: newKey}))
			},
		},
		{
			name:  "a key file that is not there is an error before NATS stops",
			setup: func(dir string) { s.Require().NoError(os.Remove(keyPath(dir))) },
			validateFunc: func(r rotation) {
				s.ErrorContains(r.err, "read the key of the store")
				s.Empty(r.actions)
			},
		},
		{
			name:         "a stop of NATS that fails changes nothing",
			unitFails:    func(a string, run int) bool { return a == stop && run == 1 },
			validateFunc: putBack("stop NATS", stop, stop, start),
		},
		{
			name:         "a store that cannot be read changes nothing",
			fsFails:      nth(avfs.FnStat, storePath, 1),
			validateFunc: putBack("read the store", stop, stop, start),
		},
		{
			name:         "a directory of the rotation that cannot be made changes nothing",
			fsFails:      nth(avfs.FnMkdirAll, rotPath, 1),
			validateFunc: putBack(storekey.RotateDir+": injected", stop, stop, start),
		},
		{
			name: "an ID of the new key that cannot be written changes nothing",
			setup: func(dir string) {
				s.Require().
					NoError(os.MkdirAll(filepath.Join(rotPath(dir), storekey.KeyIDFile, "x"), 0o750))
			},
			validateFunc: putBack("write the ID of the new key", stop, stop, start),
		},
		{
			name:         "a directory of the rotation that cannot have the owner changes nothing",
			fsFails:      nth(avfs.FnLchown, rotPath, 1),
			validateFunc: putBack("the owner of the store", stop, stop, start),
		},
		{
			name:         "a store that cannot move changes nothing",
			fsFails:      nth(avfs.FnRename, storePath, 1),
			validateFunc: putBack("move the store to", stop, stop, start),
		},
		{
			name: "a copy that fails puts back the old store",
			setup: func(dir string) {
				s.Require().
					NoError(os.WriteFile(keyPath(dir), []byte(strings.Repeat("c3", 32)+"\n"), 0o640))
			},
			validateFunc: func(r rotation) {
				s.ErrorContains(r.err, "copy the store")
				s.Equal([]string{stop, stop, start}, r.actions)
				keyIs(r, strings.Repeat("c3", 32))
				s.NoDirExists(rotPath(r.dir))
				s.Equal(jobs, runJob(s.T(), storekey.Store{Dir: r.dir, Key: oldKey}))
			},
		},
		{
			name:         "an interrupt after the stop puts back the old store and starts NATS",
			cancels:      stop,
			validateFunc: putBack("context canceled", stop, stop, start),
		},
		{
			name:         "an old store that cannot be read after the copy puts it back",
			fsFails:      nth(avfs.FnStat, movedPath, 1),
			validateFunc: putBack("read the old store", stop, stop, start),
		},
		{
			name:         "a new store that cannot have the mode puts back the old store",
			fsFails:      nth(avfs.FnChmod, storePath, 1),
			validateFunc: putBack("the mode of the old one", stop, stop, start),
		},
		{
			name:         "a new store that cannot have the owner puts back the old store",
			fsFails:      nth(avfs.FnLchown, storePath, 1),
			validateFunc: putBack("the owner of the old one", stop, stop, start),
		},
		{
			name:         "a new store that cannot sync puts back the old store",
			fsFails:      nth(avfs.FnOpenFile, storePath, 1),
			validateFunc: putBack("to the disk", stop, stop, start),
		},
		{
			name:         "a new key that cannot be written puts back the old store",
			fsFails:      nth(avfs.FnLstat, keyPath, 1),
			validateFunc: putBack("write the new key", stop, stop, start),
		},
		{
			name:         "a start of NATS on the new store that fails puts back the old key and store",
			unitFails:    func(a string, run int) bool { return a == start && run == 1 },
			validateFunc: putBack("start NATS", stop, start, stop, start),
		},
		{
			name:    "an old store that cannot be removed after the start stays in rotate",
			fsFails: nth(avfs.FnRemoveAll, movedPath, 1),
			validateFunc: func(r rotation) {
				s.ErrorContains(r.err, "NATS runs with the new key")
				s.Equal([]string{stop, start}, r.actions)
				keyIs(r, newKey)
				s.DirExists(rotPath(r.dir))
				s.Equal(jobs, runJob(s.T(), storekey.Store{Dir: r.dir, Key: newKey}))
			},
		},
		{
			name:         "an undo that cannot write the old key keeps the two stores",
			unitFails:    func(a string, run int) bool { return a == start && run == 1 },
			fsFails:      nth(avfs.FnLstat, keyPath, 2),
			validateFunc: kept("the rotation did not undo", newKey, stop, start),
		},
		{
			name: "an undo that cannot stop NATS keeps the two stores",
			unitFails: func(a string, run int) bool {
				return a == start && run == 1 || a == stop && run == 2
			},
			validateFunc: kept("the rotation did not undo", oldKey, stop, start, stop),
		},
		{
			name:         "an undo that cannot read the old store keeps the two stores",
			unitFails:    func(a string, run int) bool { return a == start && run == 1 },
			fsFails:      nth(avfs.FnStat, movedPath, 2),
			validateFunc: kept("the rotation did not undo", oldKey, stop, start, stop),
		},
		{
			name:         "an undo that cannot remove the new store keeps the two stores",
			unitFails:    func(a string, run int) bool { return a == start && run == 1 },
			fsFails:      nth(avfs.FnRemoveAll, storePath, 1),
			validateFunc: kept("remove the new store", oldKey, stop, start, stop),
		},
		{
			name:      "an undo that cannot move the old store back keeps it in rotate",
			unitFails: func(a string, run int) bool { return a == start && run == 1 },
			fsFails:   nth(avfs.FnRename, movedPath, 1),
			validateFunc: func(r rotation) {
				s.ErrorContains(r.err, "move the old store back")
				s.Equal([]string{stop, start, stop}, r.actions)
				keyIs(r, oldKey)
			},
		},
		{
			name:      "an undo that cannot remove its directory says so",
			unitFails: func(a string, run int) bool { return a == stop && run == 1 },
			fsFails:   nth(avfs.FnRemoveAll, rotPath, 1),
			validateFunc: func(r rotation) {
				s.ErrorContains(r.err, storekey.RotateDir+": injected")
				s.Equal([]string{stop, stop}, r.actions)
				keyIs(r, oldKey)
			},
		},
		{
			name:         "an undo that cannot start NATS with the old key says so",
			unitFails:    func(a string, _ int) bool { return a == start },
			validateFunc: putBack("start NATS with the old key", stop, start, stop, start),
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			dir := s.T().TempDir()
			s.Require().NoError(os.WriteFile(keyPath(dir), []byte(oldKey+"\n"), 0o640))
			seed(s.T(), storekey.Store{Dir: dir, Key: oldKey})
			if tt.setup != nil {
				tt.setup(dir)
			}
			var fsys avfs.VFS = osfs.New()
			if tt.fsFails != nil {
				fsys = failing(fsys, tt.fsFails(dir))
			}
			ctx, cancel := context.WithCancel(context.Background())
			s.T().Cleanup(cancel)
			r := rotation{dir: dir}
			runs := map[string]int{}
			unit := func(ctx context.Context, action string) error {
				// As exec.CommandContext, a canceled ctx runs nothing.
				if err := ctx.Err(); err != nil {
					r.actions = append(r.actions, action+": "+err.Error())

					return err
				}
				r.actions = append(r.actions, action)
				runs[action]++
				if action == tt.cancels && runs[action] == 1 {
					cancel()
				}
				if tt.unitFails != nil && tt.unitFails(action, runs[action]) {
					return errors.New("unit failed")
				}

				return nil
			}

			r.res, r.err = storekey.Rotate(ctx, storekey.Rotation{
				FS: ownerFS{VFS: fsys}, StoreDir: dir, KeyFile: keyPath(dir), NewKey: newKey,
				Unit: unit,
			})

			s.Empty(audittest.Leaks(oldKey, nil, s.spans.Ended()))
			s.Empty(audittest.Leaks(newKey, nil, s.spans.Ended()))
			tt.validateFunc(r)
		})
	}
}

func TestRotatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(RotatePublicTestSuite))
}
