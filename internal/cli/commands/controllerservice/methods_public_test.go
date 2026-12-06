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

package controllerservice_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/controllerservice"
	"github.com/osapi-io/osapi/internal/serviceinstall"
)

type MethodsPublicTestSuite struct {
	suite.Suite
	fs  avfs.VFS
	ran []string
	// fail makes each command that holds one of its strings fail.
	fail []string
	// outFail makes each output command that holds it fail.
	outFail string
	// copied is each file that WriteFile wrote, with its mode and owner.
	copied map[string]string
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.fs = memfs.New()
	s.ran = nil
	s.fail = nil
	s.outFail = ""
	s.copied = map[string]string{}
}

const (
	natsAuth = "/var/lib/osapi/nats/pki/nats-auth"
	natsTLS  = "/var/lib/osapi/nats/pki/tls"
	copies   = "/var/lib/osapi/controller/nats-auth"
)

// natsOnHost makes the directories of a NATS server on this host, and with
// operator the files of its operator.
func (s *MethodsPublicTestSuite) natsOnHost(
	operator bool,
) {
	s.Require().NoError(s.fs.MkdirAll(natsTLS, 0o2770))
	if !operator {
		return
	}
	s.Require().NoError(s.fs.MkdirAll(natsAuth, 0o700))
	for _, name := range []string{
		"controller.creds", "system.creds", "agent-signing.nk", "join-signing.nk",
		"account.pub", "operator-signing.nk", "account.jwt", "operator.nk", "setup.creds",
	} {
		s.Require().
			NoError(avfs.WriteFile(s.fs, filepath.Join(natsAuth, name), []byte(name), 0o600))
	}
}

// deps are those of root on goos, with a controller that makes the
// certificate of its API when ready.
func (s *MethodsPublicTestSuite) deps(
	goos string,
	ready bool,
) controllerservice.Deps {
	failed := func(c string) error {
		for _, f := range s.fail {
			if strings.Contains(c, f) {
				return errors.New("failed")
			}
		}

		return nil
	}

	return controllerservice.Deps{
		FS:     s.fs,
		GOOS:   goos,
		EUID:   func() int { return 0 },
		Binary: func() (string, error) { return "/usr/local/bin/osapi", nil },
		Run: func(_ context.Context, name string, args ...string) error {
			c := strings.Join(append([]string{name}, args...), " ")
			s.ran = append(s.ran, c)

			return failed(c)
		},
		Output: func(_ context.Context, name string, args ...string) (string, error) {
			c := strings.Join(append([]string{name}, args...), " ")
			if s.outFail != "" && strings.Contains(c, s.outFail) {
				return "", errors.New("failed")
			}
			if strings.HasPrefix(c, "id -u") {
				return "980\n", nil
			}

			return "981\n", nil
		},
		ConfigFile: "/etc/osapi/controller.yaml",
		KeyDir:     "/var/lib/osapi/controller/pki",
		NATSKeyDir: "/var/lib/osapi/nats/pki",
		Wait: func(_ context.Context, file string) bool {
			s.ran = append(s.ran, "wait "+file)

			return ready
		},
		MakeDir: func(_ context.Context, dir string, mode uint32, uid int, gid int) error {
			c := fmt.Sprintf("makedir %s %o %d:%d", dir, mode, uid, gid)
			s.ran = append(s.ran, c)

			return failed(c)
		},
		ReadFile: func(_ context.Context, dir string, name string) ([]byte, error) {
			if err := failed("read " + name); err != nil {
				return nil, err
			}

			return avfs.ReadFile(s.fs, filepath.Join(dir, name))
		},
		WriteFile: func(
			_ context.Context,
			dir string,
			name string,
			data []byte,
			mode uint32,
			uid int,
			gid int,
		) error {
			if err := failed("write " + name); err != nil {
				return err
			}
			s.copied[filepath.Join(dir, name)] = fmt.Sprintf("%s %o %d:%d", data, mode, uid, gid)

			return nil
		},
	}
}

// noWrite is a file system that cannot write the file named.
type noWrite struct {
	avfs.VFS
	name string
}

func (f noWrite) WriteFile(name string, data []byte, perm fs.FileMode) error {
	if name == f.name {
		return errors.New("read-only")
	}

	return f.VFS.WriteFile(name, data, perm)
}

// noRemove is a file system that cannot remove.
type noRemove struct {
	avfs.VFS
}

func (noRemove) RemoveAll(string) error { return errors.New("read-only") }

// noMkdir is a file system that cannot make the directory named.
type noMkdir struct {
	avfs.VFS
	name string
}

func (f noMkdir) MkdirAll(name string, perm fs.FileMode) error {
	if name == f.name {
		return errors.New("read-only")
	}

	return f.VFS.MkdirAll(name, perm)
}

// noStat is a file system that cannot stat the file named.
type noStat struct {
	avfs.VFS
	name string
}

func (f noStat) Stat(name string) (fs.FileInfo, error) {
	if name == f.name {
		return nil, fs.ErrPermission
	}

	return f.VFS.Stat(name)
}

// read is the content of the file name.
func (s *MethodsPublicTestSuite) read(
	name string,
) string {
	b, err := avfs.ReadFile(s.fs, name)
	s.Require().NoError(err)

	return string(b)
}

func (s *MethodsPublicTestSuite) TestInstall() {
	tests := []struct {
		name         string
		goos         string
		euid         int
		ready        bool
		in           controllerservice.InstallInput
		setup        func()
		deps         func(d controllerservice.Deps) controllerservice.Deps
		wantErr      string
		wantIs       error
		validateFunc func(got controllerservice.InstallOutput)
	}{
		{
			name:  "when NATS made its operator on this host, the controller gets a copy of its files",
			ready: true,
			setup: func() { s.natsOnHost(true) },
			validateFunc: func(got controllerservice.InstallOutput) {
				s.True(got.Ready)
				s.Equal("/etc/systemd/system/osapi-controller.service", got.Service)
				s.Equal([]string{
					copies + "/controller.creds", copies + "/system.creds",
					copies + "/agent-signing.nk", copies + "/join-signing.nk",
					copies + "/account.pub", copies + "/operator-signing.nk",
					copies + "/account.jwt",
				}, got.Credentials)
				s.Equal(map[string]string{
					copies + "/controller.creds":    "controller.creds 600 980:981",
					copies + "/system.creds":        "system.creds 600 980:981",
					copies + "/agent-signing.nk":    "agent-signing.nk 600 980:981",
					copies + "/join-signing.nk":     "join-signing.nk 600 980:981",
					copies + "/account.pub":         "account.pub 600 980:981",
					copies + "/operator-signing.nk": "operator-signing.nk 600 980:981",
					copies + "/account.jwt":         "account.jwt 600 980:981",
				}, s.copied)
				cfg := s.read("/etc/osapi/controller.yaml")
				s.Contains(cfg, "key_dir: /var/lib/osapi/controller/pki")
				s.Contains(cfg, "creds_file: "+copies+"/controller.creds")
				s.Contains(cfg, "signing_key_file: "+copies+"/agent-signing.nk")
				s.Contains(cfg, "join_signing_key_file: "+copies+"/join-signing.nk")
				s.Contains(cfg, "account_jwt_file: "+copies+"/account.jwt")
				s.Contains(cfg, "operator_signing_key_file: "+copies+"/operator-signing.nk")
				s.Contains(cfg, "system_creds_file: "+copies+"/system.creds")
				s.Contains(cfg, "scoped: true")
				unit := s.read(got.Service)
				s.Contains(
					unit,
					"ExecStart=/usr/local/bin/osapi -f /etc/osapi/controller.yaml controller start\n",
				)
				s.Contains(unit, "User=osapi-controller\n")
				s.Contains(unit, "SupplementaryGroups=osapi-nats\n")
				s.Contains(unit, "ReadWritePaths="+natsTLS+"\n")
				s.Contains(unit, "Wants=osapi-nats.service\nAfter=osapi-nats.service\n")
				s.Equal([]string{
					"getent group osapi-controller",
					"getent passwd osapi-controller",
					"getent group osapi-admin",
					"makedir /var/lib/osapi 755 0:0",
					"makedir /var/lib/osapi/controller 700 980:981",
					"makedir /var/lib/osapi/controller/pki 700 980:981",
					"makedir " + copies + " 700 980:981",
					"chown osapi-controller:osapi-controller /etc/osapi/controller.yaml",
					"systemctl daemon-reload",
					"systemctl enable --now osapi-controller",
					"wait /var/lib/osapi/controller/pki/api.crt",
				}, s.ran)
			},
		},
		{
			name:  "when NATS on this host has static users, nothing is copied and the unit still rotates its certificate",
			setup: func() { s.natsOnHost(false) },
			validateFunc: func(got controllerservice.InstallOutput) {
				s.Empty(got.Credentials)
				s.Empty(s.copied)
				s.NotContains(s.read("/etc/osapi/controller.yaml"), "creds_file")
				s.Contains(s.read(got.Service), "SupplementaryGroups=osapi-nats\n")
				s.False(got.Ready)
				s.Contains(got.Next, "read the log of the service")
			},
		},
		{
			name: "when NATS is not on this host, the unit has no group of NATS",
			validateFunc: func(got controllerservice.InstallOutput) {
				unit := s.read(got.Service)
				s.NotContains(unit, "SupplementaryGroups=")
				s.NotContains(unit, "ReadWritePaths=")
				s.NotContains(unit, "osapi-nats.service")
			},
		},
		{
			name: "when the config file is there, --force replaces it",
			in:   controllerservice.InstallInput{Force: true},
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/etc/osapi", 0o755))
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/etc/osapi/controller.yaml", []byte("old"), 0o600))
			},
			validateFunc: func(_ controllerservice.InstallOutput) {
				s.NotEqual("old", s.read("/etc/osapi/controller.yaml"))
			},
		},
		{
			name: "when the config file is there, install refuses it",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/etc/osapi", 0o755))
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/etc/osapi/controller.yaml", []byte("old"), 0o600))
			},
			wantIs: serviceinstall.ErrExists,
		},
		{
			name:   "when the user is not root, it is refused",
			euid:   1000,
			wantIs: serviceinstall.ErrNotRoot,
		},
		{
			name:   "when the host is not Linux, it is refused",
			goos:   "darwin",
			wantIs: serviceinstall.ErrPlatform,
		},
		{
			name: "when the binary cannot be found, it is an error",
			deps: func(d controllerservice.Deps) controllerservice.Deps {
				d.Binary = func() (string, error) { return "", errors.New("gone") }

				return d
			},
			wantErr: "find this binary: gone",
		},
		{
			name:    "when the user cannot be made, it is an error",
			setup:   func() { s.fail = []string{"getent passwd", "useradd"} },
			wantErr: "useradd --system",
		},
		{
			name:    "when the IDs of the user cannot be read, it is an error",
			setup:   func() { s.outFail = "id -u" },
			wantErr: "id -u osapi-controller",
		},
		{
			name: "when the directory above the state cannot be made, it is an error",
			deps: func(d controllerservice.Deps) controllerservice.Deps {
				d.FS = noMkdir{VFS: s.fs, name: "/var/lib"}

				return d
			},
			wantErr: "make /var/lib",
		},
		{
			name:    "when a directory of the state cannot be made, it is an error",
			setup:   func() { s.fail = []string{"makedir /var/lib/osapi/controller/pki"} },
			wantErr: "failed",
		},
		{
			name: "when the files of NATS cannot be looked at, it is an error",
			deps: func(d controllerservice.Deps) controllerservice.Deps {
				d.FS = noStat{VFS: s.fs, name: natsAuth + "/controller.creds"}

				return d
			},
			wantErr: "read the credentials of NATS",
		},
		{
			name: "when the directory of the copies cannot be made, it is an error",
			setup: func() {
				s.natsOnHost(true)
				s.fail = []string{"makedir " + copies}
			},
			wantErr: "failed",
		},
		{
			name: "when a file of NATS cannot be read, it is an error",
			setup: func() {
				s.natsOnHost(true)
				s.fail = []string{"read system.creds"}
			},
			wantErr: "failed",
		},
		{
			name: "when a copy cannot be written, it is an error",
			setup: func() {
				s.natsOnHost(true)
				s.fail = []string{"write account.jwt"}
			},
			wantErr: "failed",
		},
		{
			name: "when the config cannot be written, it is an error",
			deps: func(d controllerservice.Deps) controllerservice.Deps {
				d.FS = noWrite{VFS: s.fs, name: "/etc/osapi/controller.yaml"}

				return d
			},
			wantErr: "write /etc/osapi/controller.yaml",
		},
		{
			name:    "when the config cannot be given to the user, it is an error",
			setup:   func() { s.fail = []string{"chown"} },
			wantErr: "chown /etc/osapi/controller.yaml",
		},
		{
			name: "when the unit cannot be written, it is an error",
			deps: func(d controllerservice.Deps) controllerservice.Deps {
				d.FS = noWrite{VFS: s.fs, name: "/etc/systemd/system/osapi-controller.service"}

				return d
			},
			wantErr: "write /etc/systemd/system/osapi-controller.service",
		},
		{
			name:    "when the unit cannot be started, it is an error",
			setup:   func() { s.fail = []string{"enable --now"} },
			wantErr: "systemctl enable --now osapi-controller: failed",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			goos := tc.goos
			if goos == "" {
				goos = "linux"
			}
			if tc.setup != nil {
				tc.setup()
			}
			d := s.deps(goos, tc.ready)
			euid := tc.euid
			d.EUID = func() int { return euid }
			if tc.deps != nil {
				d = tc.deps(d)
			}

			got, err := controllerservice.Install(context.Background(), d, tc.in)

			switch {
			case tc.wantIs != nil:
				s.ErrorIs(err, tc.wantIs)
			case tc.wantErr != "":
				s.ErrorContains(err, tc.wantErr)
			default:
				s.Require().NoError(err)
				tc.validateFunc(got)
			}
		})
	}
}

func (s *MethodsPublicTestSuite) TestUninstall() {
	tests := []struct {
		name         string
		goos         string
		in           controllerservice.UninstallInput
		setup        func()
		deps         func(d controllerservice.Deps) controllerservice.Deps
		wantErr      string
		wantIs       error
		validateFunc func(got controllerservice.UninstallOutput)
	}{
		{
			name: "when the service is there, it is stopped and its unit removed, and the state stays",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/etc/systemd/system", 0o755))
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/etc/systemd/system/osapi-controller.service", nil, 0o644))
				s.Require().NoError(s.fs.MkdirAll("/var/lib/osapi/controller/pki", 0o700))
			},
			validateFunc: func(got controllerservice.UninstallOutput) {
				s.Equal([]string{"/etc/systemd/system/osapi-controller.service"}, got.Removed)
				s.Equal(
					[]string{"systemctl disable --now osapi-controller", "systemctl daemon-reload"},
					s.ran,
				)
				_, err := s.fs.Stat("/var/lib/osapi/controller/pki")
				s.NoError(err)
			},
		},
		{
			name: "when --purge is given, the config and the state go too",
			in:   controllerservice.UninstallInput{Purge: true},
			setup: func() {
				s.fail = []string{"disable"}
				s.Require().NoError(s.fs.MkdirAll("/etc/osapi", 0o755))
				s.Require().NoError(avfs.WriteFile(s.fs, "/etc/osapi/controller.yaml", nil, 0o600))
				s.Require().NoError(s.fs.MkdirAll("/var/lib/osapi/controller/pki", 0o700))
			},
			validateFunc: func(got controllerservice.UninstallOutput) {
				s.Equal(
					[]string{"/etc/osapi/controller.yaml", "/var/lib/osapi/controller"},
					got.Removed,
				)
			},
		},
		{
			name:   "when the host is not Linux, it is refused",
			goos:   "darwin",
			wantIs: serviceinstall.ErrPlatform,
		},
		{
			name: "when a file cannot be removed, it is an error",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/etc/systemd/system", 0o755))
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/etc/systemd/system/osapi-controller.service", nil, 0o644))
			},
			deps: func(d controllerservice.Deps) controllerservice.Deps {
				d.FS = noRemove{VFS: s.fs}

				return d
			},
			wantErr: "remove /etc/systemd/system/osapi-controller.service",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			goos := tc.goos
			if goos == "" {
				goos = "linux"
			}
			if tc.setup != nil {
				tc.setup()
			}
			d := s.deps(goos, false)
			if tc.deps != nil {
				d = tc.deps(d)
			}

			got, err := controllerservice.Uninstall(context.Background(), d, tc.in)

			switch {
			case tc.wantIs != nil:
				s.ErrorIs(err, tc.wantIs)
			case tc.wantErr != "":
				s.ErrorContains(err, tc.wantErr)
			default:
				s.Require().NoError(err)
				tc.validateFunc(got)
			}
		})
	}
}
