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
	"io/fs"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	providermocks "github.com/osapi-io/osapi/internal/provider/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile/mocks"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

func TestStepsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepsPublicTestSuite))
}

func (s *StepsPublicTestSuite) TestStepsChecked() {
	tests := []struct {
		name    string
		check   func(managedfile.WriteInput) error
		wantErr string
	}{
		{name: "when the check passes, root writes the file"},
		{
			name:    "when the check fails, root writes nothing",
			check:   func(managedfile.WriteInput) error { return errors.New("not this content") },
			wantErr: "not this content",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			check := tc.check
			if check == nil {
				check = func(managedfile.WriteInput) error { return nil }
			}
			defer internalbehavior.Unregister("probe")
			b := internalbehavior.Lookup(behavior.Register(behavior.Define(
				"probe",
				"Probe",
				behavior.Options(
					managedfile.StepsChecked(false, check, "/etc/x/*.conf")...),
			)).Name())
			fs := memfs.New()
			out, err := b.PrivilegedStep("write").Run(context.Background(), behavior.Host{FS: fs},
				managedfile.WriteInput{Path: "/etc/x/a.conf", Content: []byte("on\n"), Mode: 0o644})
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				_, statErr := fs.Stat("/etc/x/a.conf")
				s.Error(statErr)

				return
			}
			s.NoError(err)
			s.Equal(managedfile.StepResult{Changed: true}, out)
		})
	}
}

func (s *StepsPublicTestSuite) TestCopy() {
	in := managedfile.CopyInput{
		Path: "/opt/app/big.bin", Name: "0123456789abcdef0123456789abcdef", Size: 70000,
		SHA256: strings.Repeat("a", 64), Mode: 0o640, FreeDisk: 1024,
	}
	tests := []struct {
		name           string
		rootEquivalent bool
		validateFunc   func(step *internalbehavior.PrivilegedStep)
	}{
		{
			name: "when the step is declared, its record is the path, the size and the SHA-256",
			validateFunc: func(step *internalbehavior.PrivilegedStep) {
				s.Require().NotNil(step)
				s.Require().NoError(step.Check(in))
				s.Equal(map[string]string{
					"path": in.Path, "name": in.Name, "size": "70000", "sha256": in.SHA256,
					"mode": "0640", "owner": "", "group": "", "free_disk": "1024",
				}, step.Record(in))
				s.Equal([]string{"/opt/**"}, step.WritePaths)
				// The unit of the step runs for agent.broker.runtime.
				s.Zero(step.Runtime)
				s.False(step.RootEq)
			},
		},
		{
			name: "when the name is not 32 hex characters, the check refuses it",
			validateFunc: func(step *internalbehavior.PrivilegedStep) {
				bad := in
				bad.Name = "../../etc/shadow"
				s.ErrorContains(step.Check(bad), "name")
			},
		},
		{
			name:           "when the paths are root equivalent, the step is",
			rootEquivalent: true,
			validateFunc: func(step *internalbehavior.PrivilegedStep) {
				s.True(step.RootEq)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer internalbehavior.Unregister("probe")
			b := internalbehavior.Lookup(behavior.Register(behavior.Define(
				"probe",
				"Probe",
				managedfile.Copy(tc.rootEquivalent, "/opt/**"),
			)).Name())

			tc.validateFunc(b.PrivilegedStep("copy"))
		})
	}
}

func (s *StepsPublicTestSuite) TestWriteStep() {
	accounts := func() *memfs.MemFS {
		fs := memfs.New()
		s.Require().NoError(fs.MkdirAll("/etc/x", 0o755))
		s.Require().NoError(fs.WriteFile("/etc/passwd",
			[]byte("root:x:0:0::/root:/bin/sh\napp:x:1000:1000::/home/app:/bin/sh\n"), 0o644))
		s.Require().NoError(fs.WriteFile("/etc/group", []byte("root:x:0:\napp:x:1000:\n"), 0o644))

		return fs
	}
	in := func(owner, group string) managedfile.WriteInput {
		return managedfile.WriteInput{
			Path: "/etc/x/a.conf", Content: []byte("on\n"), Mode: 0o644,
			Owner: owner, Group: group,
		}
	}
	tests := []struct {
		name string
		in   managedfile.WriteInput
		// onDisk is the file that is there before the step, with its mode;
		// "" is no file.
		onDisk     string
		onDiskMode uint32
		// fail is the filesystem call that fails, or "".
		fail avfs.FnVFS
		// users replaces gohai's read of the accounts, when it is set.
		users       func(context.Context, source.Sources) (*users.Info, error)
		wantChanged bool
		wantOwner   [2]int
		wantMode    uint32
		wantErr     error
		wantErrText string
	}{
		{
			name:        "when the file is not there, it is written with its mode",
			in:          in("", ""),
			wantChanged: true,
			wantMode:    0o644,
		},
		{
			name:       "when the file has the content and the mode, nothing changes",
			in:         in("", ""),
			onDisk:     "on\n",
			onDiskMode: 0o644,
			wantMode:   0o644,
		},
		{
			name:        "when the file has the content and another mode, the mode is set",
			in:          in("", ""),
			onDisk:      "on\n",
			onDiskMode:  0o600,
			wantChanged: true,
			wantMode:    0o644,
		},
		{
			name:        "when the owner and the group are set",
			in:          in("app", "app"),
			wantChanged: true,
			wantOwner:   [2]int{1000, 1000},
			wantMode:    0o644,
		},
		{
			name:        "when only the owner is set",
			in:          in("app", ""),
			wantChanged: true,
			wantOwner:   [2]int{1000, 0},
			wantMode:    0o644,
		},
		{
			name:        "when only the group is set",
			in:          in("", "app"),
			wantChanged: true,
			wantOwner:   [2]int{0, 1000},
			wantMode:    0o644,
		},
		{
			name:       "when the file has them already",
			in:         in("root", "root"),
			onDisk:     "on\n",
			onDiskMode: 0o644,
			wantMode:   0o644,
		},
		{
			name:    "when the owner is not a user",
			in:      in("nobody", ""),
			wantErr: managedfile.ErrNoAccount,
		},
		{
			name:    "when the group is not a group",
			in:      in("", "nobody"),
			wantErr: managedfile.ErrNoAccount,
		},
		{
			name:    "when the mode has a setuid bit",
			in:      managedfile.WriteInput{Path: "/etc/x/a.conf", Mode: 0o4755},
			wantErr: managedfile.ErrSpecialMode,
		},
		{
			name: "when the accounts cannot be read",
			in:   in("app", ""),
			users: func(context.Context, source.Sources) (*users.Info, error) {
				return nil, errors.New("boom")
			},
			wantErrText: "read the accounts: boom",
		},
		{
			name:    "when gohai gives no accounts",
			in:      in("app", ""),
			users:   func(context.Context, source.Sources) (*users.Info, error) { return nil, nil },
			wantErr: managedfile.ErrNoAccount,
		},
		{
			name:        "when the directory cannot be made",
			in:          in("", ""),
			fail:        avfs.FnMkdirAll,
			wantErrText: "create directory: refused",
		},
		{
			name:        "when the file cannot be written",
			in:          in("", ""),
			fail:        avfs.FnOpenFile,
			wantErrText: "write file:",
		},
		{
			name:        "when the file cannot be read after the write",
			in:          in("", ""),
			fail:        avfs.FnLstat,
			wantErrText: "stat file: refused",
		},
		{
			name:        "when the mode cannot be set",
			in:          in("", ""),
			onDisk:      "on\n",
			onDiskMode:  0o600,
			fail:        avfs.FnChmod,
			wantErrText: "set mode:",
		},
		{
			name:        "when the filesystem refuses the owner",
			in:          in("app", ""),
			fail:        avfs.FnChown,
			wantErrText: "set ownership: refused",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.users != nil {
				managedfile.SetCollectUsers(tc.users)
			}
			base := accounts()
			if tc.onDisk != "" {
				s.Require().NoError(base.WriteFile("/etc/x/a.conf", []byte(tc.onDisk), 0o644))
				s.Require().NoError(base.Chmod("/etc/x/a.conf", fs.FileMode(tc.onDiskMode)))
			}
			var vfs avfs.VFS = base
			if tc.fail != 0 {
				failing := failfs.New(base)
				s.Require().NoError(failing.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
						if fn == tc.fail {
							return errors.New("refused")
						}

						return nil
					}))
				vfs = failing
			}

			got, err := managedfile.WriteStep(context.Background(),
				behavior.Host{Platform: behavior.PlatformDebian, FS: vfs}, tc.in)

			switch {
			case tc.wantErr != nil:
				s.ErrorIs(err, tc.wantErr)
			case tc.wantErrText != "":
				s.ErrorContains(err, tc.wantErrText)
			default:
				s.Require().NoError(err)
				s.Equal(tc.wantChanged, got.Changed)
				data, err := base.ReadFile("/etc/x/a.conf")
				s.Require().NoError(err)
				s.Equal(string(tc.in.Content), string(data))
				info, err := base.Lstat("/etc/x/a.conf")
				s.Require().NoError(err)
				s.Equal(fs.FileMode(tc.wantMode), info.Mode().Perm())
				st := base.ToSysStat(info)
				s.Equal(tc.wantOwner, [2]int{st.Uid(), st.Gid()})
			}
		})
	}
}

func (s *StepsPublicTestSuite) TestCopyStep() {
	const (
		dest  = "/opt/app/big.bin"
		name  = "0123456789abcdef0123456789abcdef"
		other = "fedcba9876543210fedcba9876543210"
	)
	content := strings.Repeat("x", 100)
	sum := managedfile.Checksum([]byte(content))
	dir := managedfile.Defaults.Staging
	in := managedfile.CopyInput{Path: dest, Name: name, Size: 100, SHA256: sum, Mode: 0o640}
	with := func(f func(*managedfile.CopyInput)) managedfile.CopyInput {
		c := in
		f(&c)

		return c
	}
	staged := func(vfs avfs.VFS, data string) {
		s.Require().NoError(vfs.MkdirAll(dir, 0o700))
		s.Require().NoError(vfs.WriteFile(dir+"/"+name, []byte(data), 0o600))
	}
	hostDir := s.T().TempDir()
	tests := []struct {
		name  string
		in    managedfile.CopyInput
		setup func(vfs avfs.VFS)
		free  uint64
		// vfs is the file system of the step, from the memfs of setup;
		// nil is the memfs.
		vfs func(base avfs.VFS) avfs.VFS
		// fail is the filesystem call that fails.
		fail avfs.FnVFS
		// stopped is true when systemd stops the unit of the step: its
		// SIGTERM cancels the context of the command.
		stopped      bool
		validateFunc func(vfs avfs.VFS, got managedfile.StepResult, err error)
	}{
		{
			name: "when systemd stops the copy, the file stays and no temporary file stays",
			in:   in,
			setup: func(vfs avfs.VFS) {
				staged(vfs, content)
				s.Require().NoError(vfs.MkdirAll("/opt/app", 0o755))
				s.Require().NoError(vfs.WriteFile(dest, []byte("old\n"), 0o640))
			},
			stopped: true,
			validateFunc: func(vfs avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, context.Canceled)
				s.ErrorContains(err, "the copy stopped")
				data, readErr := vfs.ReadFile(dest)
				s.Require().NoError(readErr)
				s.Equal("old\n", string(data))
				entries, readErr := vfs.ReadDir("/opt/app")
				s.Require().NoError(readErr)
				s.Len(entries, 1)
			},
		},
		{
			name:  "when the file system of the step streams, the copy reads through it",
			in:    in,
			setup: func(vfs avfs.VFS) { staged(vfs, content) },
			vfs:   func(base avfs.VFS) avfs.VFS { return streamed{base} },
			validateFunc: func(vfs avfs.VFS, got managedfile.StepResult, err error) {
				s.Require().NoError(err)
				s.True(got.Changed)
				data, err := vfs.ReadFile(dest)
				s.Require().NoError(err)
				s.Equal(content, string(data))
			},
		},
		{
			name: "when the staged name opens a directory through the stream, it is refused",
			in:   in,
			setup: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir+"/"+name, 0o700))
			},
			vfs: func(base avfs.VFS) avfs.VFS { return streamed{base} },
			validateFunc: func(_ avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, managedfile.ErrStaged)
				s.ErrorContains(err, "not a regular file")
			},
		},
		{
			name: "when the file system is the host's, the copy opens with no link",
			in:   with(func(c *managedfile.CopyInput) { c.Path = hostDir + "/app/big.bin" }),
			setup: func(avfs.VFS) {
				cfg := managedfile.Defaults
				cfg.Staging = hostDir + "/staging"
				internalbehavior.Lookup(managedfile.Name).SetSettings(cfg)
				s.Require().NoError(os.MkdirAll(cfg.Staging, 0o700))
				s.Require().NoError(os.WriteFile(cfg.Staging+"/"+name, []byte(content), 0o600))
			},
			vfs: func(avfs.VFS) avfs.VFS { return osfs.New() },
			validateFunc: func(_ avfs.VFS, got managedfile.StepResult, err error) {
				s.Require().NoError(err)
				s.True(got.Changed)
				data, err := os.ReadFile(hostDir + "/app/big.bin")
				s.Require().NoError(err)
				s.Equal(content, string(data))
			},
		},
		{
			name: "when the staged file on the host has two links, it is refused",
			in:   with(func(c *managedfile.CopyInput) { c.Path = hostDir + "/app/linked.bin" }),
			setup: func(avfs.VFS) {
				if runtime.GOOS != "linux" {
					s.T().Skip("osfs counts the links of a file only on Linux")
				}
				cfg := managedfile.Defaults
				cfg.Staging = hostDir + "/linked"
				internalbehavior.Lookup(managedfile.Name).SetSettings(cfg)
				s.Require().NoError(os.MkdirAll(cfg.Staging, 0o700))
				s.Require().NoError(os.WriteFile(cfg.Staging+"/"+name, []byte(content), 0o600))
				s.Require().NoError(os.Link(cfg.Staging+"/"+name, cfg.Staging+"/"+other))
			},
			vfs: func(avfs.VFS) avfs.VFS { return osfs.New() },
			validateFunc: func(_ avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, managedfile.ErrStaged)
				s.ErrorContains(err, "has 2 links")
				_, statErr := os.Stat(hostDir + "/app/linked.bin")
				s.ErrorIs(statErr, fs.ErrNotExist)
			},
		},
		{
			name: "when the target is a directory, the copy fails",
			in:   in,
			setup: func(vfs avfs.VFS) {
				staged(vfs, content)
				s.Require().NoError(vfs.MkdirAll(dest, 0o755))
			},
			validateFunc: func(_ avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorContains(err, "copy file")
			},
		},
		{
			name:  "when the directory of the target cannot be made, it fails",
			in:    in,
			setup: func(vfs avfs.VFS) { staged(vfs, content) },
			fail:  avfs.FnMkdirAll,
			validateFunc: func(_ avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorContains(err, "create directory")
			},
		},
		{
			name:  "when the staged file has the size and the SHA-256, it is copied with its mode",
			in:    in,
			setup: func(vfs avfs.VFS) { staged(vfs, content) },
			validateFunc: func(vfs avfs.VFS, got managedfile.StepResult, err error) {
				s.Require().NoError(err)
				s.True(got.Changed)
				data, err := vfs.ReadFile(dest)
				s.Require().NoError(err)
				s.Equal(content, string(data))
				info, err := vfs.Stat(dest)
				s.Require().NoError(err)
				s.Equal(fs.FileMode(0o640), info.Mode().Perm())
				// The step never renames the staged file.
				_, err = vfs.Stat(dir + "/" + name)
				s.NoError(err)
			},
		},
		{
			name: "when the file already has the SHA-256 and the mode, nothing changes",
			in:   in,
			setup: func(vfs avfs.VFS) {
				staged(vfs, content)
				s.Require().NoError(vfs.MkdirAll("/opt/app", 0o755))
				s.Require().NoError(vfs.WriteFile(dest, []byte(content), 0o640))
			},
			validateFunc: func(_ avfs.VFS, got managedfile.StepResult, err error) {
				s.Require().NoError(err)
				s.False(got.Changed)
			},
		},
		{
			name: "when the file has the SHA-256 and another mode, only the mode changes",
			in:   in,
			setup: func(vfs avfs.VFS) {
				staged(vfs, content)
				s.Require().NoError(vfs.MkdirAll("/opt/app", 0o755))
				s.Require().NoError(vfs.WriteFile(dest, []byte(content), 0o600))
			},
			validateFunc: func(_ avfs.VFS, got managedfile.StepResult, err error) {
				s.Require().NoError(err)
				s.True(got.Changed)
			},
		},
		{
			name: "when the staged file is shorter than the size, the file stays",
			in:   in,
			setup: func(vfs avfs.VFS) {
				staged(vfs, content[:50])
				s.Require().NoError(vfs.MkdirAll("/opt/app", 0o755))
				s.Require().NoError(vfs.WriteFile(dest, []byte("old\n"), 0o640))
			},
			validateFunc: func(vfs avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, managedfile.ErrStaged)
				s.ErrorContains(err, "shorter than 100 bytes")
				data, readErr := vfs.ReadFile(dest)
				s.Require().NoError(readErr)
				s.Equal("old\n", string(data))
				entries, readErr := vfs.ReadDir("/opt/app")
				s.Require().NoError(readErr)
				// No temporary file stays.
				s.Len(entries, 1)
			},
		},
		{
			name:  "when the staged file is longer than the size, it is refused",
			in:    in,
			setup: func(vfs avfs.VFS) { staged(vfs, content+"y") },
			validateFunc: func(vfs avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, managedfile.ErrStaged)
				s.ErrorContains(err, "longer than 100 bytes")
				_, statErr := vfs.Stat(dest)
				s.ErrorIs(statErr, fs.ErrNotExist)
			},
		},
		{
			name:  "when the staged file has another SHA-256, it is refused",
			in:    with(func(c *managedfile.CopyInput) { c.SHA256 = strings.Repeat("0", 64) }),
			setup: func(vfs avfs.VFS) { staged(vfs, content) },
			validateFunc: func(_ avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, managedfile.ErrStaged)
				s.ErrorContains(err, "its SHA-256 is "+sum)
			},
		},
		{
			name:  "when the name is not 32 hex characters, it is refused",
			in:    with(func(c *managedfile.CopyInput) { c.Name = "../../etc/shadow" }),
			setup: func(vfs avfs.VFS) { staged(vfs, content) },
			validateFunc: func(_ avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, managedfile.ErrStaged)
			},
		},
		{
			name: "when the staged file is a link, it is refused",
			in:   with(func(c *managedfile.CopyInput) { c.Name = other }),
			setup: func(vfs avfs.VFS) {
				staged(vfs, content)
				s.Require().NoError(vfs.Symlink(dir+"/"+name, dir+"/"+other))
			},
			validateFunc: func(_ avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, managedfile.ErrStaged)
				s.ErrorContains(err, "not a regular file")
			},
		},
		{
			name: "when the staged file has two links, it is refused",
			in:   in,
			setup: func(vfs avfs.VFS) {
				staged(vfs, content)
				s.Require().NoError(vfs.Link(dir+"/"+name, dir+"/"+other))
			},
			validateFunc: func(_ avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, managedfile.ErrStaged)
				s.ErrorContains(err, "has 2 links")
			},
		},
		{
			name: "when the owner of the staging directory does not own the staged file, it is refused",
			in:   in,
			setup: func(vfs avfs.VFS) {
				staged(vfs, content)
				s.Require().NoError(vfs.Chown(dir+"/"+name, 1000, 1000))
			},
			validateFunc: func(_ avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, managedfile.ErrStaged)
				s.ErrorContains(err, "the agent does not own it")
			},
		},
		{
			name:  "when the staging directory is not there, it fails",
			in:    in,
			setup: func(avfs.VFS) {},
			validateFunc: func(_ avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorContains(err, "stat the staging directory")
			},
		},
		{
			name: "when the staging directory is a file, it is refused",
			in:   in,
			setup: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll("/var/lib/osapi/agent", 0o755))
				s.Require().NoError(vfs.WriteFile(dir, []byte("x"), 0o600))
			},
			validateFunc: func(_ avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, managedfile.ErrStaged)
			},
		},
		{
			name:  "when the mode has a special bit, it is refused",
			in:    with(func(c *managedfile.CopyInput) { c.Mode = 0o4755 }),
			setup: func(vfs avfs.VFS) { staged(vfs, content) },
			validateFunc: func(_ avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, managedfile.ErrSpecialMode)
			},
		},
		{
			name:  "when the copy would keep less than free_disk of the input free, it is refused",
			in:    with(func(c *managedfile.CopyInput) { c.FreeDisk = 1 << 20 }),
			setup: func(vfs avfs.VFS) { staged(vfs, content) },
			free:  1 << 20,
			validateFunc: func(vfs avfs.VFS, _ managedfile.StepResult, err error) {
				s.ErrorIs(err, managedfile.ErrStaging)
				_, statErr := vfs.Stat(dest)
				s.ErrorIs(statErr, fs.ErrNotExist)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			base := memfs.New()
			tc.setup(base)
			var vfs avfs.VFS = base
			if tc.vfs != nil {
				vfs = tc.vfs(base)
			}
			if tc.fail != 0 {
				failing := failfs.New(base)
				s.Require().NoError(failing.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
						if fn == tc.fail {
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
			managedfile.SetFreeSpace(func(avfs.VFS, string) (uint64, error) { return free, nil })

			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			if tc.stopped {
				stop()
			}

			got, err := managedfile.CopyStep(ctx,
				behavior.Host{Platform: behavior.PlatformDebian, FS: vfs}, tc.in)

			tc.validateFunc(vfs, got, err)
		})
	}
}

func (s *StepsPublicTestSuite) TestThrough() {
	tests := []struct {
		name string
		// own is true for a provider that host.Build made for managedfile.
		own bool
	}{
		{name: "when the provider is managedfile's own, a write goes through the step", own: true},
		{name: "when the provider is not managedfile's own, it stays as it is"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			esc := hostmocks.NewMockEscalator(ctrl)
			state := providermocks.NewMockFileState(ctrl)
			h := behavior.Host{
				Platform:  "debian",
				FS:        memfs.New(),
				FileState: state,
				Escalator: esc,
			}
			if !tc.own {
				other := mocks.NewMockProvider(ctrl)
				s.Equal(other, managedfile.Through(other, h, "sysctl"))

				return
			}
			p, err := behavior.Build(managedfile.Behavior, h)
			s.Require().NoError(err)
			esc.EXPECT().
				Escalate(gomock.Any(), "sysctl", "write", gomock.Any()).
				Return([]byte(`{"changed":true}`), nil)
			state.EXPECT().KVGet(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, jetstream.ErrKeyNotFound)
			// The record before the file, and the record after it.
			state.EXPECT().KVPut(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(uint64(1), nil).Times(2)
			bound := managedfile.Through(p.(managedfile.Provider), h, "sysctl")
			changed, err := bound.Write(context.Background(),
				managedfile.File{Path: "/etc/sysctl.d/osapi-a.conf", Content: []byte("a = 1\n")})
			s.NoError(err)
			s.True(changed)
		})
	}
}

func (s *StepsPublicTestSuite) TearDownSubTest() {
	managedfile.ResetCollectUsers()
	managedfile.ResetFreeSpace()
	internalbehavior.Lookup(managedfile.Name).SetSettings(nil)
}

// streamed is a file system that opens a file to read with OpenStream, as
// the guard of a step does.
type streamed struct {
	avfs.VFS
}

// OpenStream opens name to read.
func (v streamed) OpenStream(
	name string,
) (avfs.File, error) {
	return v.Open(name)
}
