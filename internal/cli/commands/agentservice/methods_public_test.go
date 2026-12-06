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
package agentservice_test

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

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/cli/commands/agentservice"
)

type MethodsPublicTestSuite struct {
	suite.Suite
	fs  avfs.VFS
	ran []string
	// fail makes each command that holds one of its strings fail.
	fail []string
	// out is the output of each dscl command that holds a key; a read of a
	// group that is not in it fails, and a search that is not in it finds
	// nothing.
	out map[string]string
	// outFail makes each output command that holds it fail.
	outFail string
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

func (s *MethodsPublicTestSuite) SetupSuite() {
	behavior.Reset()
	behavior.Register(behavior.Define("sysctl", "Kernel parameters", behavior.Node,
		behavior.Groups("adm")))
}

func (s *MethodsPublicTestSuite) TearDownSuite() {
	behavior.Reset()
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.fs = memfs.New()
	s.ran = nil
	s.fail = nil
	s.outFail = ""
	s.out = map[string]string{
		"-read /Groups/_osapi PrimaryGroupID":       "PrimaryGroupID: 201\n",
		"-read /Groups/_osapi-admin PrimaryGroupID": "PrimaryGroupID: 202\n",
		"id -u ":                   "999\n",
		"id -g ":                   "998\n",
		"getent group osapi-admin": "osapi-admin:x:997:\n",
	}
	// The kernel default of the range of ping, which holds no group.
	s.Require().NoError(s.fs.MkdirAll("/proc/sys/net/ipv4", 0o755))
	s.Require().NoError(avfs.WriteFile(s.fs, "/proc/sys/net/ipv4/ping_group_range",
		[]byte("1\t0\n"), 0o644))
}

// deps are root's on goos, with a join that arrives when joined.
func (s *MethodsPublicTestSuite) deps(
	goos string,
	joined bool,
) agentservice.Deps {
	return agentservice.Deps{
		FS:     s.fs,
		GOOS:   goos,
		EUID:   func() int { return 0 },
		Binary: func() (string, error) { return "/usr/local/bin/osapi", nil },
		Run: func(_ context.Context, name string, args ...string) error {
			c := strings.Join(append([]string{name}, args...), " ")
			s.ran = append(s.ran, c)
			for _, f := range s.fail {
				if strings.Contains(c, f) {
					return errors.New("failed")
				}
			}

			return nil
		},
		Output: func(_ context.Context, name string, args ...string) (string, error) {
			c := strings.Join(append([]string{name}, args...), " ")
			if s.outFail != "" && strings.Contains(c, s.outFail) {
				return "", errors.New("failed")
			}
			for k, v := range s.out {
				if strings.Contains(c, k) {
					return v, nil
				}
			}
			if strings.Contains(c, "-read") {
				return "", errors.New("no such record")
			}

			return "", nil
		},
		ConfigFile: "/etc/osapi/osapi.yaml",
		KeyDir:     "/var/lib/osapi/agent/pki",
		Enabled:    "/etc/osapi/privileged/enabled",
		Wait:       func(context.Context, string) bool { return joined },
		MakeDir: func(_ context.Context, dir string, mode uint32, uid int, gid int) error {
			c := fmt.Sprintf("makedir %s %o %d:%d", dir, mode, uid, gid)
			s.ran = append(s.ran, c)
			for _, f := range s.fail {
				if strings.Contains(c, f) {
					return errors.New("failed")
				}
			}

			return nil
		},
	}
}

// noRemove is a file system that cannot remove.
type noRemove struct {
	avfs.VFS
}

func (noRemove) RemoveAll(string) error { return errors.New("read-only") }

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

const join = "tls://nats.example.com:4222?fp=SHA256%3Aab&ns=osapi&token=osapi_jt_t1.secret"

// read is the content of the file name.
func (s *MethodsPublicTestSuite) read(
	name string,
) string {
	b, err := avfs.ReadFile(s.fs, name)
	s.Require().NoError(err)

	return string(b)
}

func (s *MethodsPublicTestSuite) TestInstall() {
	ctx := context.Background()

	s.Run("linux: a range of ping that cannot be read stops the install", func() {
		s.Require().NoError(s.fs.Remove("/proc/sys/net/ipv4/ping_group_range"))
		_, err := agentservice.Install(ctx, s.deps("linux", true),
			agentservice.InstallInput{Join: join})
		s.ErrorContains(err, "read /proc/sys/net/ipv4/ping_group_range")
	})
	s.Run("linux: the accounts, the config, the units, the broker and the join", func() {
		s.fail = []string{"getent"}
		got, err := agentservice.Install(ctx, s.deps("linux", true), agentservice.InstallInput{
			Join: join, Labels: map[string]string{"group": "web"}, Privileged: []string{"sysctl"},
		})
		s.Require().NoError(err)
		s.True(got.Joined)
		s.Equal("/etc/systemd/system/osapi-agent.service", got.Service)
		s.Equal([]string{"sysctl"}, got.Enabled)
		cfg := s.read("/etc/osapi/osapi.yaml")
		s.Contains(cfg, "join: "+join)
		s.Contains(cfg, "key_dir: /var/lib/osapi/agent/pki")
		s.Contains(cfg, "group: web")
		info, _ := s.fs.Stat("/etc/osapi/osapi.yaml")
		s.Equal("-rw-------", info.Mode().Perm().String())
		unit := s.read(got.Service)
		s.Contains(unit, "ExecStart=/usr/local/bin/osapi -f /etc/osapi/osapi.yaml agent start")
		s.Contains(unit, "User=osapi\n")
		s.Contains(unit, "SupplementaryGroups=adm\n")
		s.Contains(unit, "Wants=osapi-privileged.socket\nAfter=osapi-privileged.socket\n")
		s.Contains(s.read("/etc/systemd/system/osapi-privileged.socket"),
			"ListenStream=/run/osapi/privileged.sock")
		s.Contains(s.read("/etc/systemd/system/osapi-privileged@.service"),
			"ExecStart=/usr/local/bin/osapi agent privileged serve")
		s.Contains(s.read("/etc/osapi/privileged/enabled"), "\nsysctl\n")
		s.Equal([]string{
			"getent group osapi",
			"groupadd --system osapi",
			"getent passwd osapi",
			"useradd --system --gid osapi --home-dir /var/lib/osapi/agent --no-create-home " +
				"--shell /usr/sbin/nologin osapi",
			"getent group osapi-admin",
			"groupadd --system osapi-admin",
			"chown osapi:osapi /etc/osapi/osapi.yaml",
			"makedir /var/lib/osapi 755 0:0",
			"makedir /var/lib/osapi/agent 711 999:998",
			"makedir /var/lib/osapi/agent/pki 2750 999:997",
			"makedir /var/lib/osapi/privileged 711 0:0",
			"sysctl -p /etc/sysctl.d/60-osapi-ping.conf",
			"systemctl daemon-reload",
			"systemctl enable --now osapi-privileged.socket",
			"systemctl enable osapi-rescue-boot",
			"systemctl enable --now osapi-agent",
		}, s.ran)
		s.Contains(s.read(agentservice.PingFile),
			"# Before: 1 0\nnet.ipv4.ping_group_range = 998 998\n")
		boot := s.read("/etc/systemd/system/osapi-rescue-boot.service")
		s.Contains(boot, "Type=oneshot")
		s.Contains(boot, "Before=osapi-agent.service")
		s.Contains(boot,
			"ExecStart=/usr/local/bin/osapi -f /etc/osapi/osapi.yaml agent rescue --all")
		template := s.read("/etc/systemd/system/osapi-rescue@.service")
		s.Contains(template, "Type=notify")
		s.Contains(template, "Restart=on-failure")
		s.Contains(template,
			"ExecStart=/usr/local/bin/osapi -f /etc/osapi/osapi.yaml agent rescue --wait --job %i")
		s.NotContains(template, "[Install]")
		check := s.read("/etc/systemd/system/osapi-netplan-check@.service")
		s.Contains(check, "Type=oneshot")
		s.NotContains(check, "Restart=")
		s.Contains(check,
			"ExecStart=/usr/local/bin/osapi -f /etc/osapi/osapi.yaml agent rescue --check --job %i")
	})
	s.Run("linux: the accounts that are there and the enabled list are kept", func() {
		s.Require().NoError(s.fs.MkdirAll("/etc/osapi/privileged", 0o755))
		s.Require().NoError(avfs.WriteFile(s.fs, "/etc/osapi/privileged/enabled",
			[]byte("sysctl\n"), 0o644))
		got, err := agentservice.Install(ctx, s.deps("linux", true),
			agentservice.InstallInput{Join: join})
		s.Require().NoError(err)
		s.Equal([]string{"sysctl"}, got.Enabled)
		s.Equal("sysctl\n", s.read("/etc/osapi/privileged/enabled"))
		s.NotContains(strings.Join(s.ran, "\n"), "groupadd")
	})
	s.Run("linux: with no enabled list, it writes one that enables nothing", func() {
		got, err := agentservice.Install(ctx, s.deps("linux", true),
			agentservice.InstallInput{Join: join})
		s.Require().NoError(err)
		s.Equal([]string{}, got.Enabled)
		s.NotContains(s.read(got.Service), "SupplementaryGroups")
	})
	s.Run("macOS: the accounts, the launch daemons, bootstrapped", func() {
		s.fail = []string{"-read /Users/_osapi"}
		got, err := agentservice.Install(ctx, s.deps("darwin", true),
			agentservice.InstallInput{Join: join})
		s.Require().NoError(err)
		s.Equal("/Library/LaunchDaemons/io.osapi.agent.plist", got.Service)
		plist := s.read(got.Service)
		s.Contains(plist, "<string>io.osapi.agent</string>")
		s.Contains(plist, "<key>UserName</key>\n  <string>_osapi</string>")
		broker := s.read("/Library/LaunchDaemons/io.osapi.privileged.plist")
		s.Contains(broker, "<key>SockPathGroup</key>\n      <integer>201</integer>")
		s.Contains(s.read("/etc/osapi/osapi.yaml"),
			"key_dir: /Library/Application Support/osapi/agent/pki")
		s.Equal([]string{
			"dscl . -read /Users/_osapi",
			"dscl . -create /Users/_osapi UniqueID 201",
			"dscl . -create /Users/_osapi PrimaryGroupID 201",
			"dscl . -create /Users/_osapi UserShell /usr/bin/false",
			"dscl . -create /Users/_osapi NFSHomeDirectory /var/empty",
			"dscl . -create /Users/_osapi RealName osapi agent",
			"dscl . -create /Users/_osapi IsHidden 1",
			"chown _osapi:_osapi /etc/osapi/osapi.yaml",
			"makedir /Library/Application Support/osapi 755 0:0",
			"makedir /Library/Application Support/osapi/agent 711 999:998",
			"makedir /Library/Application Support/osapi/agent/pki 2750 999:202",
			"install -d -m 0755 -o _osapi -g _osapi /var/log/osapi",
			"launchctl bootstrap system /Library/LaunchDaemons/io.osapi.privileged.plist",
			"launchctl bootstrap system /Library/LaunchDaemons/io.osapi.agent.plist",
		}, s.ran)
	})
	s.Run("macOS: new groups get the first free ID, and a taken user ID moves", func() {
		s.out = map[string]string{
			"-search /Users UniqueID 200":        "someone\n",
			"-search /Groups PrimaryGroupID 201": "staff2\n",
			"id -u ":                             "202\n",
			"id -g ":                             "202\n",
		}
		s.fail = []string{"-read /Users/_osapi"}
		_, err := agentservice.Install(ctx, s.deps("darwin", true),
			agentservice.InstallInput{Join: join})
		s.Require().NoError(err)
		ran := strings.Join(s.ran, "\n")
		s.Contains(ran, "dscl . -create /Groups/_osapi PrimaryGroupID 202")
		s.Contains(ran, "dscl . -create /Groups/_osapi RealName _osapi")
		s.Contains(ran, "dscl . -create /Groups/_osapi-admin PrimaryGroupID 202")
		s.Contains(ran, "dscl . -create /Users/_osapi UniqueID 202")
		s.Contains(ran, "dscl . -create /Users/_osapi PrimaryGroupID 202")
	})
	s.Run("macOS: the user that is there is kept", func() {
		_, err := agentservice.Install(ctx, s.deps("darwin", true),
			agentservice.InstallInput{Join: join})
		s.Require().NoError(err)
		s.NotContains(strings.Join(s.ran, "\n"), "-create")
	})
	s.Run("a host that has not joined in a minute says where to look", func() {
		got, err := agentservice.Install(ctx, s.deps("linux", false),
			agentservice.InstallInput{Join: join})
		s.Require().NoError(err)
		s.False(got.Joined)
		s.Contains(got.Next, "read the log")
	})
	s.Run("a config that exists is kept, unless --force", func() {
		s.Require().NoError(s.fs.MkdirAll("/etc/osapi", 0o700))
		s.Require().NoError(avfs.WriteFile(s.fs, "/etc/osapi/osapi.yaml", []byte("x"), 0o600))
		_, err := agentservice.Install(ctx, s.deps("linux", true),
			agentservice.InstallInput{Join: join})
		s.ErrorIs(err, agentservice.ErrExists)
		_, err = agentservice.Install(ctx, s.deps("linux", true),
			agentservice.InstallInput{Join: join, Force: true})
		s.NoError(err)
	})

	errs := []struct {
		name    string
		goos    string
		in      agentservice.InstallInput
		setup   func(d *agentservice.Deps)
		fail    []string
		outFail string
		out     map[string]string
		want    string
		wantIs  error
	}{
		{
			name:   "not root",
			setup:  func(d *agentservice.Deps) { d.EUID = func() int { return 501 } },
			wantIs: agentservice.ErrNotRoot,
		},
		{
			name: "a string that is not a join string",
			in:   agentservice.InstallInput{Join: "http://x"},
			want: "nats://, tls:// or osapi://",
		},
		{
			name: "a behavior that osapi does not have",
			in:   agentservice.InstallInput{Join: join, Privileged: []string{"nope"}},
			want: "no behavior nope",
		},
		{
			name: "a binary that cannot be found",
			setup: func(d *agentservice.Deps) {
				d.Binary = func() (string, error) { return "", errors.New("gone") }
			},
			want: "find this binary: gone",
		},
		{
			name:   "a platform with no service manager that osapi knows",
			goos:   "windows",
			wantIs: agentservice.ErrPlatform,
		},
		{
			name: "a group that cannot be made on linux",
			fail: []string{"getent", "groupadd"},
			want: "groupadd --system osapi: failed",
		},
		{
			name: "a config that cannot be written",
			setup: func(d *agentservice.Deps) {
				d.FS = noWrite{d.FS, "/etc/osapi/osapi.yaml"}
			},
			want: "write /etc/osapi/osapi.yaml: read-only",
		},
		{
			name: "a config whose directory cannot be made",
			setup: func(d *agentservice.Deps) {
				_ = avfs.WriteFile(d.FS, "/blocked", []byte("x"), 0o600)
				d.ConfigFile = "/blocked/osapi.yaml"
			},
			want: "make the directory of /blocked/osapi.yaml",
		},
		{
			name: "a config that cannot be given to the agent",
			fail: []string{"chown"},
			want: "chown /etc/osapi/osapi.yaml: failed",
		},
		{
			name: "a key directory that cannot be made",
			fail: []string{"makedir /var/lib/osapi/agent/pki"},
			want: "failed",
		},
		{
			name:    "a user whose ID cannot be read",
			outFail: "id -u",
			want:    "id -u osapi: failed",
		},
		{
			name: "a user ID that is not a number",
			out:  map[string]string{"id -u ": "osapi\n"},
			want: `id -u osapi printed "osapi", not a number`,
		},
		{
			name:    "a group whose ID cannot be read",
			out:     map[string]string{"id -u ": "999\n"},
			outFail: "id -g",
			want:    "id -g osapi: failed",
		},
		{
			name:    "an admin group that cannot be read on linux",
			out:     map[string]string{"id -u ": "999\n", "id -g ": "998\n"},
			outFail: "getent group",
			want:    "getent group osapi-admin: failed",
		},
		{
			name: "an admin group line with no GID on linux",
			out: map[string]string{
				"id -u ": "999\n", "id -g ": "998\n", "getent group osapi-admin": "osapi-admin\n",
			},
			want: `getent group osapi-admin printed "osapi-admin"`,
		},
		{
			name: "an admin group GID that is not a number on linux",
			out: map[string]string{
				"id -u ": "999\n", "id -g ": "998\n",
				"getent group osapi-admin": "osapi-admin:x:x:",
			},
			want: `getent group osapi-admin printed "osapi-admin:x:x:"`,
		},
		{
			name: "an admin group that cannot be read on macOS",
			goos: "darwin",
			out: map[string]string{
				"-read /Groups/_osapi PrimaryGroupID": "PrimaryGroupID: 201\n",
				"id -u ":                              "999\n", "id -g ": "998\n",
				"-read /Groups/_osapi-admin PrimaryGroupID": "PrimaryGroupID: x\n",
			},
			want: "strconv.Atoi",
		},
		{
			name: "a parent of the state directory that cannot be made",
			setup: func(d *agentservice.Deps) {
				_ = avfs.WriteFile(d.FS, "/var", []byte("x"), 0o600)
			},
			want: "make /var/lib",
		},
		{
			name: "an enabled list that cannot be written",
			in:   agentservice.InstallInput{Join: join, Privileged: []string{"sysctl"}},
			setup: func(d *agentservice.Deps) {
				d.FS = noWrite{d.FS, "/etc/osapi/privileged/enabled"}
			},
			want: "write /etc/osapi/privileged/enabled: read-only",
		},
		{
			name: "an enabled list that cannot be read",
			setup: func(d *agentservice.Deps) {
				_ = d.FS.MkdirAll("/etc/osapi/privileged/enabled", 0o755)
			},
			want: "read /etc/osapi/privileged/enabled",
		},
		{
			name: "a unit that cannot be written",
			setup: func(d *agentservice.Deps) {
				d.FS = noWrite{d.FS, "/etc/systemd/system/osapi-agent.service"}
			},
			want: "write /etc/systemd/system/osapi-agent.service: read-only",
		},
		{
			name: "a service that does not start",
			fail: []string{"enable --now osapi-agent"},
			want: "systemctl enable --now osapi-agent: failed",
		},
		{
			name: "a log directory that cannot be made on macOS",
			goos: "darwin",
			fail: []string{"/var/log/osapi"},
			want: "make /var/log/osapi: failed",
		},
		{
			name:    "a group that cannot be read on macOS",
			goos:    "darwin",
			out:     map[string]string{},
			outFail: "-search",
			want:    "dscl . -search /Users UniqueID 200: failed",
		},
		{
			name:    "a group ID that cannot be searched for on macOS",
			goos:    "darwin",
			out:     map[string]string{},
			outFail: "-search /Groups",
			want:    "dscl . -search /Groups PrimaryGroupID 200: failed",
		},
		{
			name: "a group that cannot be made on macOS",
			goos: "darwin",
			out:  map[string]string{},
			fail: []string{"-create /Groups/_osapi PrimaryGroupID"},
			want: "dscl . -create /Groups/_osapi PrimaryGroupID: failed",
		},
		{
			name: "an admin group that cannot be made on macOS",
			goos: "darwin",
			out: map[string]string{
				"-read /Groups/_osapi PrimaryGroupID": "PrimaryGroupID: 201\n",
			},
			fail: []string{"-create /Groups/_osapi-admin"},
			want: "dscl . -create /Groups/_osapi-admin PrimaryGroupID: failed",
		},
		{
			name: "a user ID that cannot be searched for on macOS",
			goos: "darwin",
			out: map[string]string{
				"-read /Groups/_osapi PrimaryGroupID":       "PrimaryGroupID: 201\n",
				"-read /Groups/_osapi-admin PrimaryGroupID": "PrimaryGroupID: 202\n",
			},
			fail:    []string{"-read /Users/_osapi"},
			outFail: "-search /Users",
			want:    "dscl . -search /Users UniqueID 200: failed",
		},
		{
			name: "a user that cannot be made on macOS",
			goos: "darwin",
			fail: []string{"-read /Users/_osapi", "-create /Users/_osapi UserShell"},
			want: "dscl . -create /Users/_osapi UserShell: failed",
		},
		{
			name: "no free ID on macOS",
			goos: "darwin",
			out: map[string]string{
				"-read /Groups/_osapi-admin PrimaryGroupID": "PrimaryGroupID: 202\n",
				"-search /Users UniqueID":                   "someone\n",
			},
			want: "no ID from 200 to 400 is free for the accounts of osapi",
		},
	}
	for _, tc := range errs {
		s.Run(tc.name, func() {
			goos := tc.goos
			if goos == "" {
				goos = "linux"
			}
			if tc.in.Join == "" {
				tc.in.Join = join
			}
			if tc.out != nil {
				s.out = tc.out
			}
			s.fail = tc.fail
			s.outFail = tc.outFail
			d := s.deps(goos, true)
			if tc.setup != nil {
				tc.setup(&d)
			}
			_, err := agentservice.Install(ctx, d, tc.in)
			if tc.wantIs != nil {
				s.ErrorIs(err, tc.wantIs)

				return
			}
			s.ErrorContains(err, tc.want)
		})
	}
}

// TestRescueFiles holds the units that Install writes for the rescue: a test
// of a host writes them from the same function.
func (s *MethodsPublicTestSuite) TestRescueFiles() {
	files := agentservice.RescueFiles("/usr/local/bin/osapi", "/etc/osapi/osapi.yaml")

	paths := make([]string, 0, len(files))
	bodies := map[string]string{}
	for _, f := range files {
		paths = append(paths, f.Path)
		bodies[f.Path] = string(f.Body)
	}
	s.Equal([]string{
		"/etc/systemd/system/osapi-rescue-boot.service",
		"/etc/systemd/system/osapi-rescue@.service",
		"/etc/systemd/system/osapi-netplan-check@.service",
	}, paths)
	s.Contains(bodies[paths[0]], "agent rescue --all")
	s.Contains(bodies[paths[1]], "Type=notify")
	s.Contains(bodies[paths[2]], "Type=oneshot")
}

func (s *MethodsPublicTestSuite) TestUninstall() {
	ctx := context.Background()
	write := func(files ...string) {
		for _, f := range files {
			s.Require().NoError(s.fs.MkdirAll(f[:strings.LastIndex(f, "/")], 0o755))
			s.Require().NoError(avfs.WriteFile(s.fs, f, []byte("x"), 0o644))
		}
	}
	s.Run("stops the units and removes them, and with --purge the config, keys and list", func() {
		write("/etc/systemd/system/osapi-agent.service",
			"/etc/systemd/system/osapi-privileged.socket",
			"/etc/systemd/system/osapi-privileged@.service",
			"/etc/systemd/system/osapi-rescue-boot.service",
			"/etc/systemd/system/osapi-rescue@.service",
			"/etc/systemd/system/osapi-netplan-check@.service",
			"/etc/osapi/osapi.yaml", "/var/lib/osapi/agent/pki/x", "/etc/osapi/privileged/enabled")
		got, err := agentservice.Uninstall(ctx, s.deps("linux", true),
			agentservice.UninstallInput{Purge: true})
		s.Require().NoError(err)
		s.Equal([]string{
			"/etc/systemd/system/osapi-agent.service",
			"/etc/systemd/system/osapi-privileged.socket",
			"/etc/systemd/system/osapi-privileged@.service",
			"/etc/systemd/system/osapi-rescue-boot.service",
			"/etc/systemd/system/osapi-rescue@.service",
			"/etc/systemd/system/osapi-netplan-check@.service",
			"/etc/osapi/osapi.yaml", "/var/lib/osapi/agent/pki", "/etc/osapi/privileged/enabled",
		}, got.Removed)
		s.Equal([]string{
			"systemctl disable --now osapi-agent",
			"systemctl disable osapi-rescue-boot",
			"systemctl disable --now osapi-privileged.socket",
			"systemctl daemon-reload",
		}, s.ran)
	})
	s.Run("macOS, with nothing installed, removes nothing and is not an error", func() {
		s.fail = []string{"bootout"}
		got, err := agentservice.Uninstall(ctx, s.deps("darwin", true),
			agentservice.UninstallInput{})
		s.Require().NoError(err)
		s.Empty(got.Removed)
		s.Equal([]string{
			"launchctl bootout system/io.osapi.agent",
			"launchctl bootout system/io.osapi.privileged",
		}, s.ran)
	})
	s.Run("linux: when the range of ping cannot be put back, the units still go", func() {
		write("/etc/systemd/system/osapi-agent.service", agentservice.PingFile)
		s.Require().NoError(avfs.WriteFile(s.fs, agentservice.PingFile,
			[]byte("# Before: 1 0\n"), 0o644))
		s.fail = []string{"sysctl -w"}
		got, err := agentservice.Uninstall(ctx, s.deps("linux", true),
			agentservice.UninstallInput{})
		s.ErrorContains(err, "sysctl -w net.ipv4.ping_group_range: failed")
		s.Equal([]string{
			agentservice.PingFile,
			"/etc/systemd/system/osapi-agent.service",
		}, got.Removed)
	})
	s.Run("linux: a failed range and a unit that cannot be removed are both the error", func() {
		write("/etc/systemd/system/osapi-agent.service", agentservice.PingFile)
		s.Require().NoError(avfs.WriteFile(s.fs, agentservice.PingFile,
			[]byte("# Before: 1 0\n"), 0o644))
		s.fail = []string{"sysctl -w"}
		d := s.deps("linux", true)
		d.FS = noRemove{s.fs}
		_, err := agentservice.Uninstall(ctx, d, agentservice.UninstallInput{})
		s.ErrorContains(err, "sysctl -w net.ipv4.ping_group_range: failed")
		s.ErrorContains(err, "remove /etc/systemd/system/osapi-agent.service: read-only")
	})
	s.Run("a unit that cannot be removed is the error", func() {
		write("/etc/systemd/system/osapi-agent.service")
		d := s.deps("linux", true)
		d.FS = noRemove{s.fs}
		_, err := agentservice.Uninstall(ctx, d, agentservice.UninstallInput{})
		s.ErrorContains(err, "remove /etc/systemd/system/osapi-agent.service: read-only")
	})
	s.Run("not root, or no service manager", func() {
		d := s.deps("linux", true)
		d.EUID = func() int { return 501 }
		_, err := agentservice.Uninstall(ctx, d, agentservice.UninstallInput{})
		s.ErrorIs(err, agentservice.ErrNotRoot)
		_, err = agentservice.Uninstall(ctx, s.deps("windows", true), agentservice.UninstallInput{})
		s.ErrorIs(err, agentservice.ErrPlatform)
	})
}

func (s *MethodsPublicTestSuite) TestApplyGroups() {
	ctx := context.Background()
	unit := "/etc/systemd/system/osapi-agent.service"
	tests := []struct {
		name      string
		platform  string
		installed bool
		groups    []string
		// setup changes the dependencies of the row.
		setup        func(d *agentservice.Deps)
		validateFunc func(changed bool, err error)
	}{
		{
			name:     "when the groups are new, the unit is written again and the agent restarts",
			platform: "linux", installed: true, groups: []string{"adm"},
			validateFunc: func(changed bool, err error) {
				s.Require().NoError(err)
				s.True(changed)
				s.Contains(s.read(unit), "SupplementaryGroups=adm\n")
				s.Equal([]string{"systemctl daemon-reload", "systemctl restart osapi-agent"}, s.ran)
			},
		},
		{
			name:     "when the groups are the same, nothing changes",
			platform: "linux", installed: true,
			validateFunc: func(changed bool, err error) {
				s.Require().NoError(err)
				s.False(changed)
				s.Empty(s.ran)
			},
		},
		{
			name:     "when there is no unit, nothing changes",
			platform: "linux", groups: []string{"adm"},
			validateFunc: func(changed bool, err error) {
				s.Require().NoError(err)
				s.False(changed)
			},
		},
		{
			name:     "when the platform is macOS, a daemon has the groups of its user",
			platform: "darwin", groups: []string{"adm"},
			validateFunc: func(changed bool, err error) {
				s.Require().NoError(err)
				s.False(changed)
			},
		},
		{
			name:     "when the platform has no service manager that osapi knows",
			platform: "windows",
			validateFunc: func(_ bool, err error) {
				s.ErrorIs(err, agentservice.ErrPlatform)
			},
		},
		{
			name:     "when the binary cannot be found",
			platform: "linux",
			setup: func(d *agentservice.Deps) {
				d.Binary = func() (string, error) { return "", errors.New("gone") }
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorContains(err, "find this binary: gone")
			},
		},
		{
			name:     "when the unit cannot be written",
			platform: "linux", installed: true, groups: []string{"adm"},
			setup: func(d *agentservice.Deps) {
				d.FS = noWrite{s.fs, unit}
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorContains(err, "write "+unit+": read-only")
			},
		},
		{
			name:     "when the agent does not restart",
			platform: "linux", installed: true, groups: []string{"adm"},
			setup: func(*agentservice.Deps) {
				s.fail = []string{"restart"}
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorContains(err, "systemctl restart osapi-agent: failed")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.installed {
				_, err := agentservice.Install(ctx, s.deps("linux", true),
					agentservice.InstallInput{Join: join})
				s.Require().NoError(err)
				s.ran = nil
			}
			d := s.deps(tc.platform, true)
			if tc.setup != nil {
				tc.setup(&d)
			}

			tc.validateFunc(agentservice.ApplyGroups(ctx, d, tc.groups))
		})
	}
}
