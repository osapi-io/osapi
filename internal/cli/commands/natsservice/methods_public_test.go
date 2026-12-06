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

package natsservice_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/natsservice"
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
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.fs = memfs.New()
	s.ran = nil
	s.fail = nil
	s.outFail = ""
}

// deps are those of root on goos, with a server that makes its certificate
// when ready.
func (s *MethodsPublicTestSuite) deps(
	goos string,
	ready bool,
) natsservice.Deps {
	failed := func(c string) error {
		for _, f := range s.fail {
			if strings.Contains(c, f) {
				return errors.New("failed")
			}
		}

		return nil
	}

	return natsservice.Deps{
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
				return "990\n", nil
			}

			return "991\n", nil
		},
		ConfigFile: "/etc/osapi/nats.yaml",
		StoreDir:   "/var/lib/osapi/nats",
		KeyDir:     "/var/lib/osapi/nats/pki",
		Wait: func(_ context.Context, file string) bool {
			s.ran = append(s.ran, "wait "+file)

			return ready
		},
		MakeDir: func(_ context.Context, dir string, mode uint32, uid int, gid int) error {
			c := fmt.Sprintf("makedir %s %o %d:%d", dir, mode, uid, gid)
			s.ran = append(s.ran, c)

			return failed(c)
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
		in           natsservice.InstallInput
		setup        func()
		deps         func(d natsservice.Deps) natsservice.Deps
		wantErr      string
		wantIs       error
		validateFunc func(got natsservice.InstallOutput)
	}{
		{
			name:  "when the server starts, the user, the config, the state and the unit are made",
			ready: true,
			setup: func() { s.fail = []string{"getent"} },
			validateFunc: func(got natsservice.InstallOutput) {
				s.Equal(natsservice.InstallOutput{
					Service:    "/etc/systemd/system/osapi-nats.service",
					ConfigFile: "/etc/osapi/nats.yaml",
					Ready:      true,
					Next:       "osapi controller service install, on this host",
				}, got)
				cfg := s.read("/etc/osapi/nats.yaml")
				s.Contains(cfg, "key_dir: /var/lib/osapi/nats/pki")
				s.Contains(cfg, "store_dir: /var/lib/osapi/nats")
				info, err := s.fs.Stat("/etc/osapi/nats.yaml")
				s.Require().NoError(err)
				s.Equal(fs.FileMode(0o600), info.Mode().Perm())
				unit := s.read(got.Service)
				s.Contains(
					unit,
					"ExecStart=/usr/local/bin/osapi -f /etc/osapi/nats.yaml nats start\n",
				)
				s.Contains(unit, "User=osapi-nats\n")
				s.Contains(unit, "StateDirectory=osapi/nats\n")
				s.Contains(unit, "CapabilityBoundingSet=\n")
				s.Equal([]string{
					"getent group osapi-nats",
					"groupadd --system osapi-nats",
					"getent passwd osapi-nats",
					"useradd --system --gid osapi-nats --home-dir /var/lib/osapi/nats " +
						"--no-create-home --shell /usr/sbin/nologin osapi-nats",
					"getent group osapi-admin",
					"groupadd --system osapi-admin",
					"chown osapi-nats:osapi-nats /etc/osapi/nats.yaml",
					"makedir /var/lib/osapi 755 0:0",
					"makedir /var/lib/osapi/nats 711 990:991",
					"makedir /var/lib/osapi/nats/pki 711 990:991",
					"makedir /var/lib/osapi/nats/pki/tls 2770 990:991",
					"systemctl daemon-reload",
					"systemctl enable --now osapi-nats",
					"wait /var/lib/osapi/nats/pki/tls/nats.crt",
				}, s.ran)
			},
		},
		{
			name: "when the server makes no certificate, the output says to read its log",
			validateFunc: func(got natsservice.InstallOutput) {
				s.False(got.Ready)
				s.Contains(got.Next, "read the log of the service")
			},
		},
		{
			name: "when the config file is there, --force replaces it",
			in:   natsservice.InstallInput{Force: true},
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/etc/osapi", 0o755))
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/etc/osapi/nats.yaml", []byte("old"), 0o600))
			},
			validateFunc: func(_ natsservice.InstallOutput) {
				s.NotEqual("old", s.read("/etc/osapi/nats.yaml"))
			},
		},
		{
			name: "when the config file is there, install refuses it",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/etc/osapi", 0o755))
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/etc/osapi/nats.yaml", []byte("old"), 0o600))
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
			deps: func(d natsservice.Deps) natsservice.Deps {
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
			name: "when the config cannot be written, it is an error",
			deps: func(d natsservice.Deps) natsservice.Deps {
				d.FS = noWrite{VFS: s.fs, name: "/etc/osapi/nats.yaml"}

				return d
			},
			wantErr: "write /etc/osapi/nats.yaml",
		},
		{
			name:    "when the config cannot be given to the user, it is an error",
			setup:   func() { s.fail = []string{"chown"} },
			wantErr: "chown /etc/osapi/nats.yaml",
		},
		{
			name:    "when the IDs of the user cannot be read, it is an error",
			setup:   func() { s.outFail = "id -u" },
			wantErr: "id -u osapi-nats",
		},
		{
			name: "when the directory above the state cannot be made, it is an error",
			deps: func(d natsservice.Deps) natsservice.Deps {
				d.FS = noMkdir{VFS: s.fs, name: "/var/lib"}

				return d
			},
			wantErr: "make /var/lib",
		},
		{
			name:    "when a directory of the state cannot be made, it is an error",
			setup:   func() { s.fail = []string{"makedir /var/lib/osapi/nats/pki/tls"} },
			wantErr: "failed",
		},
		{
			name: "when the unit cannot be written, it is an error",
			deps: func(d natsservice.Deps) natsservice.Deps {
				d.FS = noWrite{VFS: s.fs, name: "/etc/systemd/system/osapi-nats.service"}

				return d
			},
			wantErr: "write /etc/systemd/system/osapi-nats.service",
		},
		{
			name:    "when the unit cannot be started, it is an error",
			setup:   func() { s.fail = []string{"enable --now"} },
			wantErr: "systemctl enable --now osapi-nats: failed",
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

			got, err := natsservice.Install(context.Background(), d, tc.in)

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
		in           natsservice.UninstallInput
		setup        func()
		deps         func(d natsservice.Deps) natsservice.Deps
		wantErr      string
		wantIs       error
		validateFunc func(got natsservice.UninstallOutput)
	}{
		{
			name: "when the service is there, it is stopped and its unit removed, and the state stays",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/etc/osapi", 0o755))
				s.Require().NoError(avfs.WriteFile(s.fs, "/etc/osapi/nats.yaml", nil, 0o600))
				s.Require().NoError(s.fs.MkdirAll("/etc/systemd/system", 0o755))
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/etc/systemd/system/osapi-nats.service", nil, 0o644))
			},
			validateFunc: func(got natsservice.UninstallOutput) {
				s.Equal([]string{"/etc/systemd/system/osapi-nats.service"}, got.Removed)
				s.Equal(
					[]string{"systemctl disable --now osapi-nats", "systemctl daemon-reload"},
					s.ran,
				)
				_, err := s.fs.Stat("/etc/osapi/nats.yaml")
				s.NoError(err)
			},
		},
		{
			name: "when --purge is given, the config and the state go too",
			in:   natsservice.UninstallInput{Purge: true},
			setup: func() {
				s.fail = []string{"disable"}
				s.Require().NoError(s.fs.MkdirAll("/etc/osapi", 0o755))
				s.Require().NoError(avfs.WriteFile(s.fs, "/etc/osapi/nats.yaml", nil, 0o600))
				s.Require().NoError(s.fs.MkdirAll("/var/lib/osapi/nats/pki", 0o711))
			},
			validateFunc: func(got natsservice.UninstallOutput) {
				s.Equal([]string{"/etc/osapi/nats.yaml", "/var/lib/osapi/nats"}, got.Removed)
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
					NoError(avfs.WriteFile(s.fs, "/etc/systemd/system/osapi-nats.service", nil, 0o644))
			},
			deps: func(d natsservice.Deps) natsservice.Deps {
				d.FS = noRemove{VFS: s.fs}

				return d
			},
			wantErr: "remove /etc/systemd/system/osapi-nats.service",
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

			got, err := natsservice.Uninstall(context.Background(), d, tc.in)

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
