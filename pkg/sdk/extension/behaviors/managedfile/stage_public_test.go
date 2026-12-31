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

package managedfile_test

import (
	"context"
	"errors"
	"io"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
)

type StagePublicTestSuite struct {
	suite.Suite

	// def is the definition of managedfile, which a row unregisters.
	def *internalbehavior.Behavior
}

func (s *StagePublicTestSuite) SetupSuite() {
	s.def = internalbehavior.Lookup(managedfile.Name)
}

func (s *StagePublicTestSuite) TearDownSubTest() {
	managedfile.ResetFreeSpace()
	if internalbehavior.Lookup(managedfile.Name) == nil {
		internalbehavior.Register(s.def)
	}
	s.def.SetSettings(nil)
}

// now is the clock of the tests.
var now = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

func (s *StagePublicTestSuite) TestSpool() {
	dir := managedfile.Defaults.Staging
	big := strings.Repeat("a", managedfile.MaxContent+1)
	tests := []struct {
		name     string
		content  string
		settings func(*managedfile.Settings)
		setup    func(vfs avfs.VFS)
		// free is the free disk, or 0 for much; freeErr fails its read.
		free    uint64
		freeErr error
		// fail is the filesystem call that fails, at its call failAt, or 1.
		fail         avfs.FnVFS
		failAt       int
		validateFunc func(vfs avfs.VFS, sp *managedfile.Spool, err error)
	}{
		{
			name:    "when the content fits the inline step, it stays in memory",
			content: "on\n",
			validateFunc: func(vfs avfs.VFS, sp *managedfile.Spool, err error) {
				s.Require().NoError(err)
				s.Equal("on\n", sp.Content())
				s.Empty(sp.Staged())
				s.Equal(int64(3), sp.Size())
				s.Equal(managedfile.Checksum([]byte("on\n")), sp.SHA256())
				_, statErr := vfs.Stat(dir)
				s.Error(statErr)
				s.NoError(sp.Remove(context.Background()))
			},
		},
		{
			name:    "when the registry does not have managedfile, the spool has the defaults",
			content: "on\n",
			setup:   func(avfs.VFS) { internalbehavior.Unregister(managedfile.Name) },
			validateFunc: func(_ avfs.VFS, sp *managedfile.Spool, err error) {
				s.Require().NoError(err)
				s.Equal("on\n", sp.Content())
			},
		},
		{
			name:    "when the content is longer than the inline step, it is staged",
			content: big,
			validateFunc: func(vfs avfs.VFS, sp *managedfile.Spool, err error) {
				s.Require().NoError(err)
				s.Empty(sp.Content())
				s.Len(sp.Staged(), 32)
				s.Equal(managedfile.Checksum([]byte(big)), sp.SHA256())
				data, readErr := vfs.ReadFile(filepath.Join(dir, sp.Staged()))
				s.Require().NoError(readErr)
				s.Equal(big, string(data))
				info, statErr := vfs.Stat(filepath.Join(dir, sp.Staged()))
				s.Require().NoError(statErr)
				s.Equal("-rw-------", info.Mode().String())
				s.Require().NoError(sp.Remove(context.Background()))
				entries, readErr := vfs.ReadDir(dir)
				s.Require().NoError(readErr)
				s.Empty(entries)
			},
		},
		{
			name:     "when the content is longer than max_size, it is refused",
			content:  big,
			settings: func(c *managedfile.Settings) { c.MaxSize = managedfile.MaxContent },
			validateFunc: func(_ avfs.VFS, _ *managedfile.Spool, err error) {
				s.ErrorIs(err, managedfile.ErrStaging)
				s.ErrorContains(err, "max_size")
			},
		},
		{
			name:     "when the staging directory has max_staged files, it is refused",
			content:  big,
			settings: func(c *managedfile.Settings) { c.MaxStaged = 1 },
			setup: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir, 0o700))
				s.Require().NoError(vfs.WriteFile(filepath.Join(dir, newStaged), nil, 0o600))
				s.Require().NoError(vfs.Chtimes(filepath.Join(dir, newStaged), now, now))
			},
			validateFunc: func(_ avfs.VFS, _ *managedfile.Spool, err error) {
				s.ErrorIs(err, managedfile.ErrStaging)
				s.ErrorContains(err, "max_staged")
			},
		},
		{
			name:     "when a staged file is stale, it is removed before the stage",
			content:  big,
			settings: func(c *managedfile.Settings) { c.MaxStaged = 1 },
			setup: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir, 0o700))
				s.Require().NoError(vfs.WriteFile(filepath.Join(dir, oldStaged), nil, 0o600))
				old := now.Add(-2 * time.Hour)
				s.Require().NoError(vfs.Chtimes(filepath.Join(dir, oldStaged), old, old))
			},
			validateFunc: func(vfs avfs.VFS, sp *managedfile.Spool, err error) {
				s.Require().NoError(err)
				entries, readErr := vfs.ReadDir(dir)
				s.Require().NoError(readErr)
				s.Require().Len(entries, 1)
				s.Equal(sp.Staged(), entries[0].Name())
			},
		},
		{
			name:    "when the disk would keep less than free_disk, it is refused",
			content: big,
			free:    1,
			validateFunc: func(_ avfs.VFS, _ *managedfile.Spool, err error) {
				s.ErrorIs(err, managedfile.ErrStaging)
				s.ErrorContains(err, "free_disk")
			},
		},
		{
			name:    "when the free disk does not read, it fails",
			content: big,
			freeErr: errors.New("no statfs"),
			validateFunc: func(_ avfs.VFS, _ *managedfile.Spool, err error) {
				s.ErrorContains(err, "read the free disk")
			},
		},
		{
			name:    "when the staging directory cannot be made, it fails",
			content: big,
			fail:    avfs.FnMkdirAll,
			validateFunc: func(_ avfs.VFS, _ *managedfile.Spool, err error) {
				s.ErrorContains(err, "make the staging directory")
			},
		},
		{
			name:    "when the staging directory does not read, it fails",
			content: big,
			fail:    avfs.FnReadDir,
			validateFunc: func(_ avfs.VFS, _ *managedfile.Spool, err error) {
				s.ErrorContains(err, "read the staging directory")
			},
		},
		{
			name:    "when a stale staged file is not removed, it fails",
			content: big,
			fail:    avfs.FnRemove,
			setup: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir, 0o700))
				s.Require().NoError(vfs.WriteFile(filepath.Join(dir, oldStaged), nil, 0o600))
				old := now.Add(-2 * time.Hour)
				s.Require().NoError(vfs.Chtimes(filepath.Join(dir, oldStaged), old, old))
			},
			validateFunc: func(_ avfs.VFS, _ *managedfile.Spool, err error) {
				s.ErrorContains(err, "remove a stale staged file")
			},
		},
		{
			name:    "when the staged file cannot be made, it fails",
			content: big,
			// The read of the staging directory opens it first.
			fail:   avfs.FnOpenFile,
			failAt: 2,
			validateFunc: func(_ avfs.VFS, _ *managedfile.Spool, err error) {
				s.ErrorContains(err, "make the staged file")
			},
		},
		{
			name:    "when the content in memory does not go to the staged file, it fails",
			content: big,
			fail:    avfs.FnFileWrite,
			validateFunc: func(_ avfs.VFS, _ *managedfile.Spool, err error) {
				s.ErrorContains(err, "stage the file")
			},
		},
		{
			name:    "when a write to the staged file fails, it fails",
			content: big,
			fail:    avfs.FnFileWrite,
			failAt:  2,
			validateFunc: func(_ avfs.VFS, _ *managedfile.Spool, err error) {
				s.ErrorContains(err, "stage the file")
			},
		},
		{
			name:    "when the staged file does not sync, the close fails",
			content: big,
			fail:    avfs.FnFileSync,
			validateFunc: func(_ avfs.VFS, _ *managedfile.Spool, err error) {
				s.ErrorContains(err, "close the staged file")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			cfg := managedfile.Defaults
			if tc.settings != nil {
				tc.settings(&cfg)
				internalbehavior.Lookup(managedfile.Name).SetSettings(cfg)
			}
			base := memfs.New()
			if tc.setup != nil {
				tc.setup(base)
			}
			var vfs avfs.VFS = base
			if tc.fail != 0 {
				calls := 0
				failing := failfs.New(base)
				s.Require().NoError(failing.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
						if fn != tc.fail {
							return nil
						}
						if calls++; calls == max(tc.failAt, 1) {
							return errors.New("refused")
						}

						return nil
					}))
				vfs = failing
			}
			free := tc.free
			if free == 0 {
				free = 1 << 40
			}
			managedfile.SetFreeSpace(
				func(avfs.VFS, string) (uint64, error) { return free, tc.freeErr },
			)
			sp := managedfile.NewSpool(vfs, int64(len(tc.content)), func() time.Time { return now })

			_, err := io.Copy(sp, strings.NewReader(tc.content))
			err = errors.Join(err, sp.Close())

			tc.validateFunc(vfs, sp, err)
		})
	}
}

// oldStaged and newStaged are the names of staged files of the rows.
const (
	oldStaged = "00000000000000000000000000000001"
	newStaged = "00000000000000000000000000000002"
)

func (s *StagePublicTestSuite) TestSweep() {
	dir := managedfile.Defaults.Staging
	tests := []struct {
		name         string
		setup        func(vfs avfs.VFS)
		validateFunc func(vfs avfs.VFS, err error)
	}{
		{
			name:  "when the staging directory is not there, nothing is removed",
			setup: func(avfs.VFS) {},
			validateFunc: func(_ avfs.VFS, err error) {
				s.NoError(err)
			},
		},
		{
			name: "when a staged file is older than stale_after, it is removed, and a new one stays",
			setup: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir, 0o700))
				for name, at := range map[string]time.Time{oldStaged: now.Add(-2 * time.Hour), newStaged: now} {
					s.Require().NoError(vfs.WriteFile(filepath.Join(dir, name), nil, 0o600))
					s.Require().NoError(vfs.Chtimes(filepath.Join(dir, name), at, at))
				}
			},
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().NoError(err)
				entries, readErr := vfs.ReadDir(dir)
				s.Require().NoError(readErr)
				s.Require().Len(entries, 1)
				s.Equal(newStaged, entries[0].Name())
			},
		},
		{
			name: "when an old entry of the staging directory is not a staged file, it stays",
			setup: func(vfs avfs.VFS) {
				old := now.Add(-2 * time.Hour)
				for _, name := range []string{"notes.txt", "0000000000000000000000000000000A"} {
					s.Require().NoError(vfs.MkdirAll(dir, 0o700))
					s.Require().NoError(vfs.WriteFile(filepath.Join(dir, name), nil, 0o600))
					s.Require().NoError(vfs.Chtimes(filepath.Join(dir, name), old, old))
				}
				s.Require().NoError(vfs.MkdirAll(filepath.Join(dir, newStaged), 0o700))
				s.Require().NoError(vfs.Chtimes(filepath.Join(dir, newStaged), old, old))
			},
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().NoError(err)
				entries, readErr := vfs.ReadDir(dir)
				s.Require().NoError(readErr)
				s.Len(entries, 3)
			},
		},
		{
			name: "when the staging directory is a file, it fails",
			setup: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(filepath.Dir(dir), 0o755))
				s.Require().NoError(vfs.WriteFile(dir, nil, 0o600))
			},
			validateFunc: func(_ avfs.VFS, err error) {
				s.ErrorContains(err, "read the staging directory")
			},
		},
		{
			name: "when stale_after is not a duration, it fails",
			setup: func(vfs avfs.VFS) {
				cfg := managedfile.Defaults
				cfg.StaleAfter = "soon"
				internalbehavior.Lookup(managedfile.Name).SetSettings(cfg)
				s.Require().NoError(vfs.MkdirAll(dir, 0o700))
			},
			validateFunc: func(_ avfs.VFS, err error) {
				s.ErrorContains(err, "the stale_after of the staged files")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			vfs := memfs.New()
			tc.setup(vfs)

			tc.validateFunc(vfs, managedfile.Sweep(vfs, now))
		})
	}
}

func (s *StagePublicTestSuite) TestFreeSpace() {
	tests := []struct {
		name         string
		vfs          avfs.VFS
		path         string
		validateFunc func(free uint64, err error)
	}{
		{
			name: "when the file system is emulated, it has no limit",
			vfs:  memfs.New(),
			path: "/var/lib/osapi/agent/staging",
			validateFunc: func(free uint64, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(math.MaxUint64), free)
			},
		},
		{
			name: "when the file system is the host's, statfs gives the free disk",
			vfs:  osfs.New(),
			path: s.T().TempDir(),
			validateFunc: func(free uint64, err error) {
				s.Require().NoError(err)
				s.Positive(free)
			},
		},
		{
			name: "when the path is not there, it fails",
			vfs:  osfs.New(),
			path: filepath.Join(s.T().TempDir(), "missing"),
			validateFunc: func(_ uint64, err error) {
				s.Error(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(managedfile.FreeSpace(tc.vfs, tc.path))
		})
	}
}

func TestStagePublicTestSuite(t *testing.T) {
	suite.Run(t, new(StagePublicTestSuite))
}
