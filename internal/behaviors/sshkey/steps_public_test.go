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

package sshkey_test

import (
	"context"
	"errors"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/ssh"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/sshkey"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

func TestStepsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepsPublicTestSuite))
}

const keysPath = "/home/osapitest/.ssh/authorized_keys"

// fp1 is the fingerprint of key1.
const (
	key1 = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJl85dcLw7lIdX+IyXEXT00CTCezv/2E1jvolleleo6Z osapitest@example"
	fp1  = "SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk"
)

// passwd is /etc/passwd of the steps' host: root, osapitest in /home, a
// second user with uid 0, and a user whose home is not its own.
const passwd = "root:x:0:0:root:/root:/bin/bash\n" +
	"osapitest:x:1001:1001::/home/osapitest:/bin/sh\n" +
	"toor:x:0:0::/home/toor:/bin/sh\n" +
	"other:x:1002:1002::/home/osapitest:/bin/sh\n"

// stepHost is a host with passwd, and with setup on it when it is not nil.
func (s *StepsPublicTestSuite) stepHost(
	setup func(fs *memfs.MemFS),
) behavior.Host {
	fs := memfs.New()
	s.Require().NoError(fs.MkdirAll("/etc", 0o755))
	s.Require().NoError(fs.WriteFile("/etc/passwd", []byte(passwd), 0o644))
	if setup != nil {
		setup(fs)
	}

	// The step runs on the filesystem of the broker, held to the paths of
	// add and remove.
	return behavior.Host{
		FS: privileged.Guard(
			fs,
			internalbehavior.Lookup(sshkey.Behavior.Name()).PrivilegedStep("add").WritePaths,
		),
	}
}

// TestRefusals: root refuses a line that is not a key, a .ssh that is a
// link, a home that is a file, a uid or a gid of 0, and a path, a uid or a
// gid that does not agree with the user's entry in /etc/passwd.
func (s *StepsPublicTestSuite) TestRefusals() {
	remove := func(p string, uid, gid int) sshkey.StepInput {
		return sshkey.StepInput{Path: p, UID: uid, GID: gid, Fingerprint: fp1}
	}
	tests := []struct {
		name    string
		step    string
		setup   func(fs *memfs.MemFS)
		in      sshkey.StepInput
		wantErr string
	}{
		{
			name:    "when the line is not a key",
			step:    "add",
			in:      sshkey.StepInput{Path: keysPath, UID: 1001, GID: 1001, Line: "not a key"},
			wantErr: "not an SSH public key",
		},
		{
			name: "when .ssh is a link",
			step: "remove",
			setup: func(fs *memfs.MemFS) {
				s.Require().NoError(fs.MkdirAll("/home/osapitest", 0o755))
				s.Require().NoError(fs.Symlink("/etc", "/home/osapitest/.ssh"))
			},
			in:      remove(keysPath, 1001, 1001),
			wantErr: "is a symbolic link",
		},
		{
			name: "when the home is a file",
			step: "remove",
			setup: func(fs *memfs.MemFS) {
				s.Require().NoError(fs.MkdirAll("/home", 0o755))
				s.Require().NoError(fs.WriteFile("/home/osapitest", nil, 0o644))
			},
			in:      remove(keysPath, 1001, 1001),
			wantErr: "not a directory",
		},
		{
			name:    "when the uid is 0",
			step:    "add",
			in:      sshkey.StepInput{Path: keysPath, UID: 0, GID: 1001, Line: key1},
			wantErr: "uid: the value does not match",
		},
		{
			name:    "when the gid is 0",
			step:    "remove",
			in:      remove(keysPath, 1001, 0),
			wantErr: "gid: the value does not match",
		},
		{
			name: "when /etc/passwd does not have the user",
			step: "add",
			in: sshkey.StepInput{
				Path: "/home/nobody/.ssh/authorized_keys",
				UID:  1001,
				GID:  1001,
				Line: key1,
			},
			wantErr: "user nobody is not in /etc/passwd",
		},
		{
			name:    "when the user has uid 0",
			step:    "remove",
			in:      remove("/home/toor/.ssh/authorized_keys", 1001, 1001),
			wantErr: "user toor has uid 0",
		},
		{
			name:    "when the home of the user is not its directory in /home",
			step:    "remove",
			in:      remove("/home/other/.ssh/authorized_keys", 1002, 1002),
			wantErr: "the home of user other is /home/osapitest, not /home/other",
		},
		{
			name:    "when the uid is not the user's",
			step:    "add",
			in:      sshkey.StepInput{Path: keysPath, UID: 1002, GID: 1001, Line: key1},
			wantErr: "owner 1002:1001 of " + keysPath + " is not 1001:1001",
		},
		{
			name:    "when the gid is not the user's",
			step:    "remove",
			in:      remove(keysPath, 1001, 1002),
			wantErr: "owner 1001:1002 of " + keysPath + " is not 1001:1001",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := internalbehavior.Lookup(sshkey.Behavior.Name()).
				PrivilegedStep(tc.step).
				Run(context.Background(),
					s.stepHost(tc.setup), tc.in)
			s.ErrorContains(err, tc.wantErr)
		})
	}
}

// TestKeys: the keys step gives only the public keys of the file, with the
// value of a command= option removed, and refuses what add and remove
// refuse.
func (s *StepsPublicTestSuite) TestKeys() {
	tests := []struct {
		name    string
		setup   func(fs *memfs.MemFS)
		user    string
		collect func(context.Context, source.Sources) (*ssh.Info, error)
		// users replaces gohai's users collector.
		users    func(context.Context, source.Sources) (*users.Info, error)
		wantKeys []sshkey.Key
		wantErr  string
	}{
		{
			name: "when the file has keys and other lines",
			setup: func(fs *memfs.MemFS) {
				s.Require().NoError(fs.MkdirAll("/home/osapitest/.ssh", 0o700))
				s.Require().NoError(fs.WriteFile(keysPath, []byte(
					"# a comment\nnot a key\n"+`command="run x" `+key1+"\n"), 0o600))
			},
			user: "osapitest",
			wantKeys: []sshkey.Key{{
				Type:        "ssh-ed25519",
				Fingerprint: fp1,
				Comment:     "osapitest@example",
				Options:     `command="[redacted]"`,
			}},
		},
		{
			name:     "when the user has no file",
			user:     "osapitest",
			wantKeys: []sshkey.Key{},
		},
		{
			name: "when the file is a link",
			setup: func(fs *memfs.MemFS) {
				s.Require().NoError(fs.MkdirAll("/home/osapitest/.ssh", 0o700))
				s.Require().NoError(fs.Symlink("/etc/passwd", keysPath))
			},
			user:    "osapitest",
			wantErr: "is a symbolic link",
		},
		{
			name: "when the home is a file",
			setup: func(fs *memfs.MemFS) {
				s.Require().NoError(fs.MkdirAll("/home", 0o755))
				s.Require().NoError(fs.WriteFile("/home/osapitest", nil, 0o644))
			},
			user:    "osapitest",
			wantErr: "not a directory",
		},
		{
			name:    "when the user is root",
			user:    "root",
			wantErr: "user root has uid 0",
		},
		{
			name:    "when the user has uid 0",
			user:    "toor",
			wantErr: "user toor has uid 0",
		},
		{
			name:    "when the home of the user is not its directory in /home",
			user:    "other",
			wantErr: "the home of user other is /home/osapitest",
		},
		{
			name:    "when the user is not a user name",
			user:    "-x",
			wantErr: "user: ",
		},
		{
			name: "when gohai fails",
			user: "osapitest",
			collect: func(context.Context, source.Sources) (*ssh.Info, error) {
				return nil, errors.New("boom")
			},
			wantErr: "boom",
		},
		{
			name: "when gohai's users collector fails",
			user: "osapitest",
			users: func(context.Context, source.Sources) (*users.Info, error) {
				return nil, errors.New("no users")
			},
			wantErr: "no users",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.collect != nil {
				sshkey.SetCollectSSH(tc.collect)
			}
			if tc.users != nil {
				sshkey.SetCollectUsers(tc.users)
			}
			out, err := internalbehavior.Lookup(sshkey.Behavior.Name()).
				PrivilegedStep("keys").
				Run(context.Background(),
					s.stepHost(tc.setup), sshkey.KeysInput{User: tc.user})
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantKeys, out.(sshkey.KeysResult).Keys)
		})
	}
}

func (s *StepsPublicTestSuite) TearDownSubTest() {
	sshkey.ResetCollectSSH()
	sshkey.ResetCollectUsers()
}
