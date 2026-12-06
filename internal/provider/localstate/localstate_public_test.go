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

package localstate_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	"github.com/osapi-io/osapi/internal/provider/localstate"
)

const (
	dir    = "/var/lib/osapi/state"
	bucket = "file-state"
)

type LocalStatePublicTestSuite struct {
	suite.Suite
}

func TestLocalStatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(LocalStatePublicTestSuite))
}

// failing is a filesystem on which fn fails, with dir made.
func failing(
	fn avfs.FnVFS,
) avfs.VFS {
	vfs := failfs.New(memfs.New())
	_ = vfs.MkdirAll(dir+"/"+bucket, 0o700)
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, _ *failfs.FailParam) error {
		if got == fn {
			return fmt.Errorf("injected %v error", fn)
		}

		return nil
	})

	return vfs
}

func (s *LocalStatePublicTestSuite) TestKVPut() {
	tests := []struct {
		name         string
		fs           func() avfs.VFS
		puts         int
		bucket       string
		key          string
		validateFunc func(vfs avfs.VFS, rev uint64, err error)
	}{
		{
			name:   "when the key is new, it writes revision 1, which only root reads",
			fs:     func() avfs.VFS { return memfs.New() },
			puts:   1,
			bucket: bucket, key: "web-01.abc",
			validateFunc: func(vfs avfs.VFS, rev uint64, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(1), rev)
				info, err := vfs.Stat(dir + "/" + bucket + "/web-01.abc")
				s.Require().NoError(err)
				s.Equal("-rw-------", info.Mode().Perm().String())
				d, err := vfs.Stat(dir + "/" + bucket)
				s.Require().NoError(err)
				s.Equal("-rwx------", d.Mode().Perm().String())
			},
		},
		{
			name:   "when the key has a record, it writes the next revision",
			fs:     func() avfs.VFS { return memfs.New() },
			puts:   3,
			bucket: bucket, key: "web-01.abc",
			validateFunc: func(_ avfs.VFS, rev uint64, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(3), rev)
			},
		},
		{
			name:   "when the key is a path, it is refused",
			fs:     func() avfs.VFS { return memfs.New() },
			puts:   1,
			bucket: bucket, key: "../../etc/passwd",
			validateFunc: func(_ avfs.VFS, _ uint64, err error) {
				s.ErrorIs(err, localstate.ErrName)
			},
		},
		{
			name:   "when the bucket is dot-dot, it is refused",
			fs:     func() avfs.VFS { return memfs.New() },
			puts:   1,
			bucket: "..", key: "x",
			validateFunc: func(_ avfs.VFS, _ uint64, err error) {
				s.ErrorIs(err, localstate.ErrName)
			},
		},
		{
			name:   "when the record does not read, it is an error",
			fs:     func() avfs.VFS { return failing(avfs.FnReadFile) },
			puts:   1,
			bucket: bucket, key: "x",
			validateFunc: func(_ avfs.VFS, _ uint64, err error) {
				s.ErrorContains(err, "read the record")
			},
		},
		{
			name:   "when the directory cannot be made, it is an error",
			fs:     func() avfs.VFS { return failing(avfs.FnMkdirAll) },
			puts:   1,
			bucket: bucket, key: "x",
			validateFunc: func(_ avfs.VFS, _ uint64, err error) {
				s.ErrorContains(err, "make the directory")
			},
		},
		{
			name:   "when the record cannot be written, it is an error",
			fs:     func() avfs.VFS { return failing(avfs.FnRename) },
			puts:   1,
			bucket: bucket, key: "x",
			validateFunc: func(_ avfs.VFS, _ uint64, err error) {
				s.ErrorContains(err, "write the record")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := tt.fs()
			st := localstate.New(vfs, dir)
			var (
				rev uint64
				err error
			)
			for i := 0; i < tt.puts; i++ {
				rev, err = st.KVPut(context.Background(), tt.bucket, tt.key, []byte("v"))
			}
			tt.validateFunc(vfs, rev, err)
		})
	}
}

func (s *LocalStatePublicTestSuite) TestKVGet() {
	tests := []struct {
		name         string
		setup        func(vfs avfs.VFS, st *localstate.Store)
		key          string
		validateFunc func(e jetstream.KeyValueEntry, err error)
	}{
		{
			name: "when the key has a record, it is the record",
			setup: func(_ avfs.VFS, st *localstate.Store) {
				_, _ = st.KVPut(context.Background(), bucket, "web-01.abc", []byte("one"))
				_, _ = st.KVPut(context.Background(), bucket, "web-01.abc", []byte("two"))
			},
			key: "web-01.abc",
			validateFunc: func(e jetstream.KeyValueEntry, err error) {
				s.Require().NoError(err)
				s.Equal("two", string(e.Value()))
				s.Equal(uint64(2), e.Revision())
				s.Equal(bucket, e.Bucket())
				s.Equal("web-01.abc", e.Key())
				s.False(e.Created().IsZero())
				s.Zero(e.Delta())
				s.Equal(jetstream.KeyValuePut, e.Operation())
			},
		},
		{
			name:  "when the key has no record, it is ErrKeyNotFound",
			setup: func(avfs.VFS, *localstate.Store) {},
			key:   "web-01.abc",
			validateFunc: func(_ jetstream.KeyValueEntry, err error) {
				s.ErrorIs(err, jetstream.ErrKeyNotFound)
			},
		},
		{
			name:  "when the key is a path, it is refused",
			setup: func(avfs.VFS, *localstate.Store) {},
			key:   "a/b",
			validateFunc: func(_ jetstream.KeyValueEntry, err error) {
				s.ErrorIs(err, localstate.ErrName)
			},
		},
		{
			name: "when the record is not JSON, it is an error",
			setup: func(vfs avfs.VFS, _ *localstate.Store) {
				_ = vfs.MkdirAll(dir+"/"+bucket, 0o700)
				_ = vfs.WriteFile(dir+"/"+bucket+"/bad", []byte("nope"), 0o600)
			},
			key: "bad",
			validateFunc: func(_ jetstream.KeyValueEntry, err error) {
				s.ErrorContains(err, "read the record")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := memfs.New()
			st := localstate.New(vfs, dir)
			tt.setup(vfs, st)
			e, err := st.KVGet(context.Background(), bucket, tt.key)
			tt.validateFunc(e, err)
		})
	}
}

// TestManagedFile checks that managedfile, which the file, service and
// sysctl behaviors write through, writes a file and keeps its record in the
// store, on a host with no NATS.
func (s *LocalStatePublicTestSuite) TestManagedFile() {
	tests := []struct {
		name         string
		validateFunc func(vfs avfs.VFS, st *localstate.Store, changed []bool, err error)
	}{
		{
			name: "when a file is written twice, the second write changes nothing",
			validateFunc: func(vfs avfs.VFS, st *localstate.Store, changed []bool, err error) {
				s.Require().NoError(err)
				s.Equal([]bool{true, false}, changed)
				data, err := vfs.ReadFile("/etc/osapi/nats.yaml")
				s.Require().NoError(err)
				s.Equal("a: 1\n", string(data))
				e, err := st.KVGet(context.Background(), bucket,
					managedfile.StateKey("web-01", "/etc/osapi/nats.yaml"))
				s.Require().NoError(err)
				s.Contains(string(e.Value()), "/etc/osapi/nats.yaml")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := memfs.New()
			s.Require().NoError(vfs.MkdirAll("/etc/osapi", 0o755))
			st := localstate.New(vfs, dir)
			p, err := host.Build(managedfile.Behavior, host.Host{
				Platform: behavior.PlatformDebian, Hostname: "web-01", FS: vfs,
				FileState: st, FileStateBucket: bucket,
			})
			s.Require().NoError(err)
			var changed []bool
			for range 2 {
				out, err := managedfile.Update(
					context.Background(),
					p.(managedfile.Provider),
					managedfile.UpdateInput{
						Path:    "/etc/osapi/nats.yaml",
						Content: "a: 1\n",
						Mode:    "0600",
					},
				)
				if err != nil {
					tt.validateFunc(vfs, st, changed, err)

					return
				}
				changed = append(changed, out.Changed)
			}
			tt.validateFunc(vfs, st, changed, nil)
		})
	}
}
