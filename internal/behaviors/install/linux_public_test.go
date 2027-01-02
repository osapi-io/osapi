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

package install_test

import (
	"cmp"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/behaviors/directory"
	dirmocks "github.com/osapi-io/osapi/internal/behaviors/directory/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	filemocks "github.com/osapi-io/osapi/internal/behaviors/file/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/group"
	groupmocks "github.com/osapi-io/osapi/internal/behaviors/group/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	servicemocks "github.com/osapi-io/osapi/internal/behaviors/service/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	sysctlmocks "github.com/osapi-io/osapi/internal/behaviors/sysctl/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/user"
	usermocks "github.com/osapi-io/osapi/internal/behaviors/user/mocks"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/natsauth"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const (
	bin = "/usr/local/bin/osapi"
	// agentYAML is the config of an agent that the install wrote: it has
	// its join string.
	agentYAML = "agent: {join: \"tls://nats.example.com:4222?token=t\"}\n"
	// certYAML is the config of an agent with labels, and a tracing with a
	// client certificate for the collector.
	certYAML = "agent: {join: \"tls://nats.example.com:4222?token=t\", labels: {group: web}}\n" +
		"telemetry: {tracing: {enabled: true, exporter: otlp, " +
		"otlp_endpoint: \"collector.example.com:4317\", tls: {enabled: true, " +
		"cert_file: /etc/ssl/agent.crt, key_file: /etc/ssl/agent.key}}}\n"
	// stdoutYAML is the config of an agent with a tracing to stdout.
	stdoutYAML = "agent: {join: \"tls://nats.example.com:4222?token=t\"}\n" +
		"telemetry: {tracing: {enabled: true, exporter: stdout}}\n"
	// runtimeYAML is the config of an agent whose broker has a runtime
	// that is not the default.
	runtimeYAML = "agent: {join: \"tls://nats.example.com:4222?token=t\", " +
		"broker: {runtime: 20m}}\n"
	// brokerTypeYAML is the config of an agent that parses as YAML, with a
	// broker that is not of its type: it does not decode.
	brokerTypeYAML = "agent:\n  broker: 7\n"
	natsCert       = "/var/lib/osapi/nats/pki/tls/nats.crt"
	natsCreds      = "/var/lib/osapi/nats/pki/nats-auth/controller.creds"
	// natsCopy is the copy of the credentials of NATS that the controller
	// reads.
	natsCopy = "/var/lib/osapi/controller/nats-auth/controller.creds"
	// controllerAuthDir is the directory of the copies of the credentials of
	// NATS, and natsTLSDir the directory of the certificate of NATS.
	controllerAuthDir = "/var/lib/osapi/controller/nats-auth"
	natsTLSDir        = "/var/lib/osapi/nats/pki/tls"
	// natsSeedCopy is the copy of a key of NATS, which a new signature keeps.
	natsSeedCopy = "/var/lib/osapi/controller/nats-auth/agent-signing.nk"
	// natsCA is the certificate of a NATS on another host, which the
	// controller trusts.
	natsCA = "/var/lib/osapi/controller/pki/nats-ca.pem"
	// natsFiles are the files that the controller takes from that host.
	natsFiles = secret.Value(`{"controller.creds":"creds-of-the-controller",` +
		`"agent-signing.nk":"seed-of-the-agents","nats.crt":"PEM of NATS"}`)
	// binSum is the content of install.BinarySum after an install of each
	// component with the binary of the tests, whose content is "osapi".
	binSum = "nats 9e6548b7728b1edb222d88dc4ecc189749e6fa73752949ccc9c0846f365245dc\ncontroller 9e6548b7728b1edb222d88dc4ecc189749e6fa73752949ccc9c0846f365245dc\nagent 9e6548b7728b1edb222d88dc4ecc189749e6fa73752949ccc9c0846f365245dc\n"
)

var errBoom = errors.New("boom")

// sumOf is the SHA-256 of content, in hex.
func sumOf(
	content string,
) string {
	sum := sha256.Sum256([]byte(content))

	return hex.EncodeToString(sum[:])
}

// accounts are the users and the groups of the fake host that a row does
// not name as missing.
var accounts = []string{
	"root", "osapi", "osapi-nats", "osapi-controller", "osapi-signer", "osapi-admin",
}

// host is the fake host of a row: what each provider answers, and the
// calls that fail.
type host struct {
	// changed is what each write answers, by its name, such as
	// "group.create", or for a file by its name and its path.
	changed map[string]bool
	// fail is the error of each call, by its name, or by its name and its
	// item, such as "group.create:osapi-admin".
	fail map[string]error
	// deployed, when set, gets the content of each file that the install
	// deploys, by its path, and the owner and the mode of each file and
	// directory, by its path and #owner.
	deployed map[string]string
	// failOnce is the error of the first of each call, by its name.
	failOnce map[string]error
	// failAgain is the error of each call after the first, by its name and
	// its item.
	failAgain map[string]error
	// ping is the range of ping that the host has.
	ping string
	// show is what systemctl show prints for each unit.
	show map[string]string
	// state is the state of each service.
	state string
	// enabled is whether each service starts at boot.
	enabled bool
	// files are the files of the host, each of the owner and the group
	// that the account reads answer, with mode 0600.
	files map[string]string
	// modes are the modes of the files that are not 0600.
	modes map[string]fs.FileMode
	// dir is what the directory read answers.
	dir directory.Entry
	// missing are the accounts and the services that a read does not find.
	missing map[string]bool
	// selinux is SELinux on the host: "" is none, "on" is enabled with no
	// module of osapi, "loaded" is enabled with it, and "badstore" is
	// enabled with a store of modules that gohai cannot read.
	selinux string
	// apparmor is AppArmor on the host: "" is none, "on" is enabled with
	// no profile of the agent, "loaded" is enabled with it, and "badlist"
	// is enabled with a list of profiles that gohai cannot read.
	apparmor string
	// later is true when the agent of the host runs the method.
	later bool
	// buildInfo, when set, replaces the build info of the staged binary, which
	// is osapi for this host.
	buildInfo func(io.ReaderAt) (*debug.BuildInfo, error)
	// guard runs the install through the guard of the step install, with the
	// paths that it declares.
	guard bool
	// fs, when set, is the filesystem of the host, which a row reads after
	// the install.
	fs avfs.VFS
	// acted, when set, runs at each action on a service, such as
	// "restart:nats": what the service does then.
	acted func(action string)
	// plan is what the install --dry-run of the copy of the binary of an
	// upgrade prints.
	plan string
	// unitOut is what the unit of a migration of an extension prints.
	unitOut string
}

// undeclared is p when no pattern of writes declares it, or empty.
func undeclared(
	writes []string,
	p string,
) string {
	if slices.ContainsFunc(writes, func(w string) bool {
		return internalbehavior.MatchWrite(w, p)
	}) {
		return ""
	}

	return p
}

// calls are the calls that the providers got, by name, such as
// "unit.act.restart:nats".
type calls []string

// updateRow, getRow and deleteRow are the rows of the tests of each method.
type (
	updateRow struct {
		name string
		// migrations, when set, are the migrations of the build.
		migrations []*migration.Migration
		host       host
		// readFile, when set, replaces the read of the NATS files.
		readFile func(context.Context, string, string) ([]byte, error)
		// retry runs the install a second time, after a first run that
		// fails; validateFunc gets the second.
		retry bool
		// next, when set, is a second call on the same host, as osapi
		// install makes for the agent; validateFunc gets the second.
		next *install.UpdateInput
		// policy, when set, replaces the SELinux module of osapi.
		policy func() (string, error)
		// specsErr, when set, is the error of the collectors of the binary.
		specsErr error
		// facts, when set, replaces the facts of a limit of SetupTest.
		facts func()
		// spansFunc, when set, gets the spans that the install ended.
		spansFunc    func(spans []sdktrace.ReadOnlySpan)
		in           install.UpdateInput
		validateFunc func(install.Result, *calls, error)
	}
	getRow struct {
		name string
		// migrations, when set, are the migrations of the build.
		migrations []*migration.Migration
		host       host
		// executable, when set, replaces the path of the binary that runs.
		executable func() (string, error)
		// readFile, when set, replaces the read of the NATS files.
		readFile func(context.Context, string, string) ([]byte, error)
		policy   func() (string, error)
		// compared, when set, is the state of each file of the trust that
		// the step compare gives the step plan.
		compared     map[string]install.State
		in           install.GetInput
		validateFunc func(install.Result, *calls, error)
	}
	deleteRow struct {
		name string
		host host
		// executable, when set, replaces the path of the binary that runs.
		executable func() (string, error)
		// spansFunc, when set, gets the spans that the uninstall ended.
		spansFunc    func(spans []sdktrace.ReadOnlySpan)
		in           install.DeleteInput
		validateFunc func(install.Result, *calls, error)
	}
)

type LinuxPublicTestSuite struct {
	suite.Suite
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}

// provider is the install provider on h, and the calls that it makes.
func (s *LinuxPublicTestSuite) provider(
	h host,
) (install.Provider, *calls) {
	ctrl := gomock.NewController(s.T())
	got := &calls{}
	seen := map[string]bool{}
	writes := internalbehavior.Lookup("install").PrivilegedStep("install").AllWrites()
	call := func(name string, item string) error {
		*got = append(*got, name+":"+item)
		// The chain writes each path through the guard of the step, so the
		// step declares each path that a row writes or removes.
		if slices.Contains(
			[]string{"dir.set", "dir.remove", "file.deploy", "file.undeploy"},
			name,
		) {
			s.Empty(undeclared(writes, item))
		}
		if err, ok := h.failAgain[name+":"+item]; ok && seen[name+":"+item] {
			return err
		}
		seen[name+":"+item] = true
		if err, ok := h.failOnce[name]; ok {
			delete(h.failOnce, name)

			return err
		}
		if err, ok := h.fail[name+":"+item]; ok {
			return err
		}

		return h.fail[name]
	}
	notFound := func(name string) error {
		if h.missing[name] {
			return behavior.ErrNotFound
		}

		return nil
	}

	fs := h.fs
	if fs == nil {
		fs = memfs.New()
	}
	// created are the groups that the install made, which a directory can
	// then have.
	created := map[string]bool{}
	groups := groupmocks.NewMockProvider(ctrl)
	groups.EXPECT().Create(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, in group.CreateInput) (bool, error) {
			created[in.Name] = true

			return h.changed["group.create"], call("group.create", in.Name)
		})
	groups.EXPECT().Get(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, name string) (group.Account, error) {
			if err := call("group.get", name); err != nil {
				return group.Account{}, err
			}

			return group.Account{Name: name, GID: 999}, notFound(name)
		})
	groups.EXPECT().List(gomock.Any()).AnyTimes().
		DoAndReturn(func(context.Context) ([]group.Account, error) {
			if err := call("group.list", ""); err != nil {
				return nil, err
			}
			var out []group.Account
			for _, name := range accounts {
				if !h.missing[name] {
					out = append(out, group.Account{Name: name, GID: 999})
				}
			}

			return out, nil
		})
	users := usermocks.NewMockProvider(ctrl)
	users.EXPECT().Create(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, in user.CreateInput) (bool, error) {
			return h.changed["user.create"], call("user.create", in.Name)
		})
	users.EXPECT().List(gomock.Any()).AnyTimes().
		DoAndReturn(func(context.Context) ([]user.Account, error) {
			if err := call("user.list", ""); err != nil {
				return nil, err
			}
			var out []user.Account
			for _, name := range accounts {
				if !h.missing["user:"+name] {
					out = append(out, user.Account{Name: name})
				}
			}

			return out, nil
		})
	dirs := dirmocks.NewMockProvider(ctrl)
	dirs.EXPECT().Set(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, d directory.Dir) (bool, error) {
			if h.missing[d.Group] && !created[d.Group] {
				return false, fmt.Errorf("group %s: %w", d.Group, directory.ErrNoAccount)
			}
			if h.deployed != nil {
				h.deployed[d.Path+"#owner"] = fmt.Sprintf("%s:%s %04o", d.Owner, d.Group, d.Mode)
			}

			return h.changed["dir.set"], call("dir.set", d.Path)
		})
	dirs.EXPECT().Get(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, path string) (directory.Entry, error) {
			return h.dir, call("dir.get", path)
		})
	dirs.EXPECT().Remove(gomock.Any(), gomock.Any(), true).AnyTimes().
		DoAndReturn(func(_ context.Context, path string, _ bool) (bool, error) {
			return h.changed["dir.remove"], call("dir.remove", path)
		})
	files := filemocks.NewMockProvider(ctrl)
	files.EXPECT().Deploy(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, in file.UpdateInput) (file.UpdateResult, error) {
			if err := call("file.deploy", in.Path); err != nil {
				return file.UpdateResult{}, err
			}
			// The file is on the host after its write, as a later step
			// reads it.
			s.Require().NoError(fs.MkdirAll(dirOf(in.Path), 0o755))
			s.Require().NoError(fs.WriteFile(in.Path, []byte(in.Content), 0o600))
			if h.deployed != nil {
				h.deployed[in.Path] = in.Content
				h.deployed[in.Path+"#owner"] = in.Owner + ":" + in.Group + " " + in.Mode
			}

			return file.UpdateResult{
				Path:    in.Path,
				Changed: h.changed["file.deploy"] || h.changed["file.deploy:"+in.Path],
			}, nil
		})
	files.EXPECT().Undeploy(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, path string) (bool, error) {
			return h.changed["file.undeploy"], call("file.undeploy", path)
		})
	units := servicemocks.NewMockProvider(ctrl)
	units.EXPECT().Deploy(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, u service.Unit, create bool) (bool, error) {
			name := "unit.update"
			if create {
				name = "unit.create"
			}
			if h.deployed != nil {
				h.deployed["unit:"+u.Name] = u.Content
			}

			return h.changed[name], call(name, u.Name)
		})
	units.EXPECT().Act(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, action string, name string) (bool, error) {
			if h.acted != nil {
				h.acted(action + ":" + name)
			}

			return h.changed["unit."+action], call("unit."+action, name)
		})
	units.EXPECT().Services(gomock.Any()).AnyTimes().
		DoAndReturn(func(context.Context) ([]service.Entry, error) {
			if err := call("unit.list", ""); err != nil {
				return nil, err
			}
			var out []service.Entry
			for _, u := range []string{
				"nats", "signer", "controller", "agent", "rescue-boot", "privileged.socket",
			} {
				if h.missing["unit:"+u] {
					continue
				}
				name, kind := u, "service"
				if base, ok := strings.CutSuffix(u, ".socket"); ok {
					name, kind = base, "socket"
				}
				out = append(out, service.Entry{
					Name: name, Kind: kind, State: h.state, Enabled: h.enabled, Managed: true,
				})
			}

			return out, nil
		})
	units.EXPECT().Remove(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, name string) (bool, error) {
			if err := call("unit.remove", name); err != nil {
				return false, err
			}

			return h.changed["unit.remove"], notFound("unit:" + name)
		})
	sysctls := sysctlmocks.NewMockProvider(ctrl)
	sysctls.EXPECT().Get(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, key string) (*sysctl.Entry, error) {
			return &sysctl.Entry{Key: key, Value: h.ping}, call("sysctl.get", key)
		})
	sysctls.EXPECT().Create(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, e sysctl.Entry) (*sysctl.CreateResult, error) {
			return &sysctl.CreateResult{Key: e.Key, Changed: h.changed["sysctl.create"]},
				call("sysctl.create", e.Value)
		})
	sysctls.EXPECT().Delete(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, key string) (*sysctl.DeleteResult, error) {
			return &sysctl.DeleteResult{Key: key, Changed: h.changed["sysctl.delete"]},
				call("sysctl.delete", key)
		})

	s.Require().NoError(fs.MkdirAll("/usr/local/bin", 0o755))
	s.Require().NoError(fs.WriteFile(bin, []byte("osapi"), 0o755))
	for path, body := range h.files {
		s.Require().NoError(fs.MkdirAll(dirOf(path), 0o755))
		mode, ok := h.modes[path]
		if !ok {
			mode = 0o600
		}
		s.Require().NoError(fs.WriteFile(path, []byte(body), mode))
		s.Require().NoError(fs.Lchown(path, 0, 999))
	}

	// The state of each component, which the install makes with the
	// directory behavior and writes the limits of its unit in.
	for _, dir := range []string{install.AgentDir, install.NATSStoreDir, install.ControllerDir} {
		s.Require().NoError(fs.MkdirAll(dir, 0o755))
	}

	exec := hostmocks.NewMockExec(ctrl)
	exec.EXPECT().RunCmd(gomock.Any(), "semodule", gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, _ string, args []string) (string, error) {
			return "", call("semodule"+args[0], args[1])
		})
	exec.EXPECT().RunCmd(gomock.Any(), "restorecon", gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, _ string, args []string) (string, error) {
			return "", call("restorecon", strings.Join(args, " "))
		})
	exec.EXPECT().RunCmd(gomock.Any(), "apparmor_parser", gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, _ string, args []string) (string, error) {
			return "", call("apparmor_parser"+args[0], args[1])
		})
	exec.EXPECT().RunCmd(gomock.Any(), "systemd-run", gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, _ string, args []string) (string, error) {
			return "", call("systemd-run", strings.Join(args, " "))
		})
	exec.EXPECT().RunCmd(gomock.Any(), "systemctl", gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, _ string, args []string) (string, error) {
			return "", call("systemctl", strings.Join(args, " "))
		})
	exec.EXPECT().RunCmd(gomock.Any(), "systemd-analyze", gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, _ string, args []string) (string, error) {
			for _, a := range args[1:] {
				*got = append(*got, "systemd-analyze.unit:"+filepath.Base(a))
			}

			return "refused", call("systemd-analyze", args[0])
		})
	exec.EXPECT().RunReadCmd(gomock.Any(), "systemd-run", gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, _ string, args []string) ([]byte, error) {
			return []byte(
					cmp.Or(h.unitOut, "[]"),
				), call(
					"systemd-run.read",
					strings.Join(args, " "),
				)
		})
	exec.EXPECT().RunReadCmd(gomock.Any(), install.PlanCopy, gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, _ string, args []string) ([]byte, error) {
			plan := cmp.Or(h.plan, `{"migrations":[]}`)

			return []byte(plan), call("plan", strings.Join(args, " "))
		})
	exec.EXPECT().RunReadCmd(gomock.Any(), "systemctl", gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, _ string, args []string) ([]byte, error) {
			return []byte(h.show[args[1]]), call("systemctl.show", args[1])
		})
	if h.apparmor != "" {
		s.Require().NoError(fs.MkdirAll("/sys/module/apparmor/parameters", 0o755))
		s.Require().
			NoError(fs.WriteFile("/sys/module/apparmor/parameters/enabled", []byte("Y\n"), 0o644))
	}
	if h.apparmor == "on" || h.apparmor == "loaded" {
		list := "other (enforce)\n"
		if h.apparmor == "loaded" {
			list += "osapi-agent (complain)\n"
		}
		s.Require().NoError(fs.MkdirAll("/sys/kernel/security/apparmor", 0o755))
		s.Require().
			NoError(fs.WriteFile("/sys/kernel/security/apparmor/profiles", []byte(list), 0o644))
		// A host with AppArmor has the directory of its profiles.
		s.Require().NoError(fs.MkdirAll("/etc/apparmor.d", 0o755))
	}
	if h.selinux != "" {
		s.Require().NoError(fs.MkdirAll("/sys/fs/selinux", 0o755))
		s.Require().NoError(fs.WriteFile("/sys/fs/selinux/enforce", []byte("1"), 0o644))
	}
	if h.apparmor == "badlist" {
		s.Require().NoError(fs.MkdirAll("/sys/kernel/security/apparmor/profiles", 0o755))
	}
	if h.selinux != "" {
		s.Require().NoError(fs.MkdirAll("/etc/selinux", 0o755))
		s.Require().NoError(fs.WriteFile("/etc/selinux/config",
			[]byte("SELINUX=enforcing\nSELINUXTYPE=minimum\n"), 0o644))
	}
	if h.selinux == "loaded" {
		s.Require().NoError(fs.MkdirAll(
			"/var/lib/selinux/minimum/active/modules/400/osapi", 0o755))
	}
	if h.selinux == "badstore" {
		s.Require().NoError(fs.MkdirAll("/var/lib/selinux/minimum/active", 0o755))
		s.Require().NoError(fs.WriteFile("/var/lib/selinux/minimum/active/modules", nil, 0o644))
	}

	if h.guard {
		fs = privileged.Guard(fs, writes)
	}

	if h.buildInfo == nil {
		h.buildInfo = build("github.com/osapi-io/osapi", "linux", runtime.GOARCH)
	}

	return install.NewLinux(install.Providers{
		Groups: groups, Users: users, Dirs: dirs, Files: files, Units: units, Sysctls: sysctls,
		Exec: exec, Later: h.later, BuildInfo: h.buildInfo,
	}, fs, time.Now), got
}

// dirOf is the directory of path.
func dirOf(
	path string,
) string {
	for i := len(path) - 1; i > 0; i-- {
		if path[i] == '/' {
			return path[:i]
		}
	}

	return "/"
}

// has is whether got has each of want.
// before checks that got has first, and a call with the prefix then
// after it.
func (s *LinuxPublicTestSuite) before(
	got *calls,
	first string,
	then string,
) {
	i := slices.Index(*got, first)
	s.Require().GreaterOrEqual(i, 0)
	j := slices.IndexFunc(*got, func(c string) bool { return strings.HasPrefix(c, then) })
	s.Require().GreaterOrEqual(j, 0)
	s.Less(i, j)
}

func (s *LinuxPublicTestSuite) has(
	got *calls,
	want ...string,
) {
	for _, w := range want {
		s.Contains([]string(*got), w)
	}
}

// natsAuthDirFile makes nats-auth a file, so a read of a file in it fails.
// oldKey and newKey are the file that the migration of the tests moves.
const (
	oldKey = "/var/lib/osapi/old/key"
	newKey = "/var/lib/osapi/new/key"
)

const natsAuthDirFile = "/var/lib/osapi/nats/pki/nats-auth"

// natsCopyDirFile does the same for the copy of the controller.
const natsCopyDirFile = "/var/lib/osapi/controller/nats-auth"

// controllerKey is the public key that the signer makes at the first start
// of the controller, and natsKey its copy for NATS.
const (
	controllerKey = "/var/lib/osapi/signer/controller.pub"
	natsKey       = "/var/lib/osapi/nats/pki/controller.pub"
)

// natsReady are the files that NATS makes at its first start, and the key
// that the controller makes at its first.
var natsReady = map[string]string{natsCert: "cert", natsCreds: "creds", controllerKey: "pub"}

// withMap is files with path, whose content is body.
func withMap(
	files map[string]string,
	path string,
	body string,
) map[string]string {
	out := maps.Clone(files)
	out[path] = body

	return out
}

func (s *LinuxPublicTestSuite) SetupTest() {
	install.SetReadFile(func(context.Context, string, string) ([]byte, error) {
		return []byte("cred"), nil
	})
	install.SetExecutable(func() (string, error) { return bin, nil })
	// A host with 8 GiB, on cgroup v2 with each controller of a limit.
	install.SetHostFacts(8<<30, "v2", []string{"cpu", "io", "memory", "pids"}, 255, nil)
}

// build is a reader of the build info of a binary whose main package is main,
// for the system os and the CPU arch.
func build(
	main string,
	os string,
	arch string,
) func(io.ReaderAt) (*debug.BuildInfo, error) {
	return func(io.ReaderAt) (*debug.BuildInfo, error) {
		return &debug.BuildInfo{Path: main, Settings: []debug.BuildSetting{
			{Key: "GOOS", Value: os}, {Key: "GOARCH", Value: arch},
		}}, nil
	}
}

// SetupSubTest gives each row the read and the binary of SetupTest, which
// the reset of the row before put back to the real ones.
func (s *LinuxPublicTestSuite) SetupSubTest() {
	s.SetupTest()
}

func (s *LinuxPublicTestSuite) TestInstall() {
	all := []install.Part{install.NATS, install.Controller, install.Agent}
	agent := []install.Part{install.Agent}
	controller := []install.Part{install.Controller}
	withConfig := map[string]string{install.AgentConfig: agentYAML}
	deployed := map[string]string{}
	traced := map[string]string{}
	tracedTLS := map[string]string{}
	tracedAll := map[string]string{}
	credentialed, credentialedKept := map[string]string{}, map[string]string{}
	credentialedMoved := map[string]string{}
	upgraded, kept, text, other := memfs.New(), memfs.New(), memfs.New(), memfs.New()
	// signs is a host whose NATS signs its credentials again at its start.
	signs := memfs.New()
	// module is a host that gets the SELinux module, which is longer than
	// the content of a step of managedfile.
	module := memfs.New()
	longModule := strings.Repeat("(allow a b (file (read)))\n", 3000)
	// big is a binary over the 1 MiB that the guard of a step reads.
	big := strings.Repeat("a", 1<<20+1)
	// limited is a host whose configs set the maps of resources, unlimited
	// one whose configs set none, and readOnly one where the limits of NATS
	// are a directory, so they do not write.
	limited, unlimited, readOnly, noTmp := memfs.New(), memfs.New(), memfs.New(), memfs.New()
	// noTmp has a directory where systemd-analyze verify writes a unit.
	s.Require().NoError(noTmp.MkdirAll(install.StateDir+"/osapi.slice/x", 0o755))
	s.Require().NoError(readOnly.MkdirAll(initsys.NATSLimits+"/x", 0o755))
	deployedLimits, deployedNoGo, deployedOld := map[string]string{}, map[string]string{}, map[string]string{}
	componentSlice, workSlice := "/etc/systemd/system/osapi.slice", "/etc/systemd/system/osapi-work.slice"
	natsLimitYAML := "nats: {resources: {systemd: {MemoryHigh: 512M}}}\n"
	limitedFiles := withMap(withMap(withMap(natsReady, install.NATSConfig, natsLimitYAML),
		install.ControllerConfig, "controller: {resources: {systemd: {CPUWeight: 100}}}\n"),
		install.AgentConfig, "agent: {join: \"tls://nats.example.com:4222?token=t\", "+
			"resources: {systemd: {MemoryHigh: 50%, IOWeight: 200}}, "+
			"broker: {resources: {systemd: {TasksMax: 64}}}}\n")
	tests := []updateRow{
		{
			name: "when the host is new, it makes and starts each component in order",
			host: host{
				files: natsReady, ping: "1\t0",
				changed: map[string]bool{
					"group.create": true, "user.create": true, "dir.set": true,
					"file.deploy": true, "unit.create": true, "unit.enable": true,
					"unit.start": true, "sysctl.create": true,
				},
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.True(r.Changed)
				s.Empty(r.Restarted)
				s.has(got,
					"group.create:osapi-nats", "user.create:osapi-nats",
					"dir.set:/var/lib/osapi/nats/pki/tls",
					"file.deploy:/etc/osapi/nats.yaml", "unit.create:nats", "unit.start:nats",
					"file.deploy:/var/lib/osapi/controller/nats-auth/controller.creds",
					"file.deploy:/etc/osapi/controller.yaml", "unit.start:controller",
					"file.deploy:"+privileged.EnabledPath, "sysctl.create:999 999",
					"unit.create:privileged@", "unit.create:rescue@",
					"unit.create:netplan-check@", "unit.enable:rescue-boot",
					"unit.create:agent", "unit.start:agent",
				)
			},
		},
		{
			name: "when the host has no admin group, it makes it before a directory of NATS has it",
			host: host{
				files: natsReady, ping: "0 2147483647",
				missing: map[string]bool{install.Admin: true},
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Less(
					slices.Index([]string(*got), "group.create:"+install.Admin),
					slices.Index([]string(*got), "dir.set:/var/lib/osapi/nats/pki/jetstream"),
				)
			},
		},
		{
			name: "when nothing drifted, it changes nothing and restarts nothing",
			host: host{
				files: map[string]string{
					natsCert: "c", natsCreds: "c", controllerKey: "pub",
					install.BinarySum: binSum, install.AgentConfig: agentYAML,
					privileged.EnabledPath: "dns\n",
				},
				ping: "0 2147483647", state: "running", enabled: true,
			},
			in: install.UpdateInput{Components: all, Binary: bin},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.False(r.Changed)
				s.Empty(r.Restarted)
				s.has(got, "unit.update:agent")
				s.NotContains([]string(*got), "sysctl.create:0 2147483647")
			},
		},
		{
			name: "when the host has a config, it keeps its content and sets its owner",
			host: host{
				files: map[string]string{
					install.AgentConfig: "agent: {join: \"tls://nats.example.com:4222?token=t\", mine: true}\n",
				},
				ping:     "0 2147483647",
				deployed: deployed,
			},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(got, "file.deploy:"+install.AgentConfig)
				s.Equal(
					"agent: {join: \"tls://nats.example.com:4222?token=t\", mine: true}\n",
					deployed[install.AgentConfig],
				)
				s.Equal("osapi:osapi 0600", deployed[install.AgentConfig+"#owner"])
			},
		},
		{
			name: "when the host has a config with other labels, it sets the labels of the " +
				"input and keeps each other key",
			host: host{
				files: map[string]string{
					install.AgentConfig: "agent: {join: \"tls://nats.example.com:4222?token=t\", " +
						"labels: {group: db, rack: r1}, nats: {client_name: hub}}\n",
				},
				ping:     "0 2147483647",
				deployed: deployed,
			},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Labels: map[string]string{"group": "web"},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal("# Written by osapi install.\nagent:\n"+
					"    join: tls://nats.example.com:4222?token=t\n"+
					"    labels:\n        group: web\n"+
					"    nats:\n        client_name: hub\n", deployed[install.AgentConfig])
			},
		},
		{
			name: "when the host has a config with another tracing, it sets the tracing of the input",
			host: host{
				files: map[string]string{
					install.AgentConfig: "agent: {join: \"tls://nats.example.com:4222?token=t\"}\n" +
						"telemetry: {tracing: {enabled: true, otlp_endpoint: old.example.com:4317}}\n",
				},
				ping:     "0 2147483647",
				deployed: deployed,
			},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Tracing: "collector.example.com:4317",
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(
					deployed[install.AgentConfig],
					"otlp_endpoint: collector.example.com:4317",
				)
				s.NotContains(deployed[install.AgentConfig], "old.example.com")
				s.Contains(
					deployed[install.AgentConfig],
					"join: tls://nats.example.com:4222?token=t",
				)
			},
		},
		{
			name: "when the input keeps the config, the labels and a tracing with a client " +
				"certificate stay",
			host: host{
				files:    map[string]string{install.AgentConfig: certYAML},
				ping:     "0 2147483647",
				deployed: deployed,
			},
			in: install.UpdateInput{Components: agent, Binary: bin, KeepConfig: true},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal(certYAML, deployed[install.AgentConfig])
			},
		},
		{
			name: "when the input keeps the config, a tracing to stdout stays",
			host: host{
				files:    map[string]string{install.AgentConfig: stdoutYAML},
				ping:     "0 2147483647",
				deployed: deployed,
			},
			in: install.UpdateInput{Components: agent, Binary: bin, KeepConfig: true},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal(stdoutYAML, deployed[install.AgentConfig])
			},
		},
		{
			name: "when the input keeps the config, the broker gets the runtime of the config " +
				"of the host",
			host: host{
				files:    map[string]string{install.AgentConfig: runtimeYAML},
				ping:     "0 2147483647",
				deployed: deployed,
			},
			in: install.UpdateInput{Components: agent, Binary: bin, KeepConfig: true},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal(runtimeYAML, deployed[install.AgentConfig])
				s.Contains(deployed["unit:privileged@"], "agent privileged serve --runtime 20m "+
					"--managedfile-staging /var/lib/osapi/agent/staging\n")
			},
		},
		{
			name: "when the host has a config, the broker gets the runtime of it",
			host: host{
				files:    map[string]string{install.AgentConfig: runtimeYAML},
				ping:     "0 2147483647",
				deployed: deployed,
			},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(deployed["unit:privileged@"], "agent privileged serve --runtime 20m "+
					"--managedfile-staging /var/lib/osapi/agent/staging\n")
			},
		},
		{
			name: "when the config of the host does not decode, it is the error and it deploys " +
				"no unit of the agent",
			host: host{
				files: map[string]string{install.AgentConfig: brokerTypeYAML},
				ping:  "0 2147483647",
			},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorContains(err, "read "+install.AgentConfig)
				s.NotContains([]string(*got), "unit.create:privileged@")
			},
		},
		{
			name: "when the input has no labels, it removes the labels of the config",
			host: host{
				files: map[string]string{
					install.AgentConfig: "agent: {join: \"tls://nats.example.com:4222?token=t\", " +
						"labels: {group: db}}\n",
				},
				ping:     "0 2147483647",
				deployed: deployed,
			},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal("# Written by osapi install.\nagent:\n"+
					"    join: tls://nats.example.com:4222?token=t\n", deployed[install.AgentConfig])
			},
		},
		{
			// An admin command, such as controller join token create, reads
			// the keys of the controller and its seeds of NATS.
			name: "when it installs the controller, the admin group reads its keys",
			host: host{files: natsReady, ping: "0 2147483647", deployed: deployed},
			in: install.UpdateInput{
				Components: []install.Part{install.Controller},
				Binary:     bin,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal("osapi-controller:osapi-admin 2711",
					deployed["/var/lib/osapi/controller#owner"])
				s.Equal("osapi-controller:osapi-admin 2750",
					deployed[install.ControllerKeyDir+"#owner"])
				s.Equal("osapi-controller:osapi-admin 2750",
					deployed["/var/lib/osapi/controller/nats-auth#owner"])
				s.Equal("osapi-controller:osapi-admin 0640", deployed[natsCopy+"#owner"])
			},
		},
		{
			// NATS makes the JetStream key in it at its first start, and
			// pki key list reads it as the admin.
			name: "when it installs NATS, the admin group reads the directory of the JetStream key",
			host: host{files: natsReady, ping: "0 2147483647", deployed: deployed},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS},
				Binary:     bin,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal("osapi-nats:osapi-admin 2750",
					deployed["/var/lib/osapi/nats/pki/jetstream#owner"])
			},
		},
		{
			// NATS makes and switches its own certificate: a client on the
			// host only passes through to nats.crt.
			name: "when it installs NATS, only NATS writes the directory of its certificate",
			host: host{files: natsReady, ping: "0 2147483647", deployed: deployed},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS},
				Binary:     bin,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal("osapi-nats:osapi-nats 0711",
					deployed["/var/lib/osapi/nats/pki/tls#owner"])
			},
		},
		{
			name: "when the binary is new, it restarts each running component",
			host: host{
				files: natsReady, ping: "0 2147483647",
				changed: map[string]bool{"file.deploy": true},
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi-nats", "osapi-controller", "osapi-agent"}, r.Restarted)
				s.has(got, "unit.restart:nats", "unit.restart:controller", "unit.restart:agent")
			},
		},
		{
			name: "when the binary is new, the controller gets the credentials that NATS signs " +
				"again at its restart",
			host: host{
				files: map[string]string{
					natsCert: "c", natsCreds: "old", natsCopy: "old", controllerKey: "pub",
					install.BinarySum: "nats old\ncontroller old\n",
				},
				fs: signs, state: "running", enabled: true, deployed: deployed,
				acted: func(action string) {
					if action == "restart:nats" {
						s.Require().
							NoError(signs.WriteFile(natsCreds, []byte("signed again"), 0o600))
					}
				},
			},
			readFile: func(_ context.Context, dir string, name string) ([]byte, error) {
				if name != "controller.creds" {
					return []byte("key"), nil
				}

				return signs.ReadFile(dir + "/" + name)
			},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS, install.Controller}, Binary: bin,
			},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Equal("signed again", deployed[natsCopy])
				s.Equal([]string{"osapi-nats", "osapi-controller"}, r.Restarted)
				s.before(got, "file.deploy:"+natsCopy, "unit.restart:controller")
			},
		},
		{
			name: "when an earlier run wrote the sum of an older binary, it restarts each component",
			host: host{
				files: map[string]string{
					natsCert: "c", natsCreds: "c", controllerKey: "pub",
					install.BinarySum: "old\n", install.AgentConfig: agentYAML,
					privileged.EnabledPath: "dns\n",
				},
				ping: "0 2147483647", state: "running", enabled: true,
			},
			in: install.UpdateInput{Components: all, Binary: bin},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi-nats", "osapi-controller", "osapi-agent"}, r.Restarted)
				s.Equal("file.deploy:"+install.BinarySum, (*got)[len(*got)-1])
			},
		},
		{
			name: "when a run with a new binary fails before its end, the next run restarts each component",
			host: host{
				files: map[string]string{
					natsCert: "c", natsCreds: "c", controllerKey: "pub",
					install.BinarySum: "old\n", install.AgentConfig: agentYAML,
					privileged.EnabledPath: "dns\n",
				},
				ping: "0 2147483647", state: "running", enabled: true,
				failOnce: map[string]error{"unit.restart": errBoom},
			},
			retry: true,
			in:    install.UpdateInput{Components: all, Binary: bin},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi-nats", "osapi-controller", "osapi-agent"}, r.Restarted)
			},
		},
		{
			name: "when the servers and then the agent get a new binary, the agent restarts too",
			host: host{
				files: map[string]string{
					natsCert: "c", natsCreds: "c", controllerKey: "pub",
					install.BinarySum: "old\n", install.AgentConfig: agentYAML,
					privileged.EnabledPath: "dns\n",
				},
				ping: "0 2147483647", state: "running", enabled: true,
			},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS, install.Controller}, Binary: bin,
			},
			next: &install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi-agent"}, r.Restarted)
			},
		},
		{
			name: "when a unit changed, it restarts that component",
			host: host{
				files: withConfig, ping: "0 10000",
				changed: map[string]bool{"unit.update": true},
			},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi-agent"}, r.Restarted)
			},
		},
		{
			name: "when restart is set, it restarts each component",
			host: host{files: withConfig, ping: "0 10000"},
			in:   install.UpdateInput{Components: agent, Binary: bin, Restart: true},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi-agent"}, r.Restarted)
			},
		},
		{
			name: "when the agent runs the install, a timer of systemd restarts the agent later",
			host: host{files: withConfig, ping: "0 10000", later: true},
			in:   install.UpdateInput{Components: agent, Binary: bin, Restart: true},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi-agent"}, r.Restarted)
				s.has(got, "systemd-run:--on-active=5s --collect "+
					"--description=osapi restart of the agent after its install "+
					"/usr/bin/systemctl restart osapi-agent.service")
				s.NotContains([]string(*got), "unit.restart:agent")
			},
		},
		{
			name: "when the staged binary has the SHA-256, it is the new binary",
			host: host{
				files: map[string]string{
					install.Staged:          "osapi 1.1.0",
					install.AgentConfig:     agentYAML,
					install.UnsignedSetting: "",
				},
				ping: "0 10000",
				fs:   upgraded,
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("osapi 1.1.0")},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal(install.Step{
					Behavior: "file", Method: "update", Item: bin, Changed: true,
				}, r.Steps[0])
				s.Equal([]string{"osapi-agent"}, r.Restarted)
				data, err := upgraded.ReadFile(bin)
				s.Require().NoError(err)
				s.Equal("osapi 1.1.0", string(data))
			},
		},
		{
			name: "when the binary is the staged one already, it does not change it",
			host: host{
				files: map[string]string{install.Staged: "osapi", install.AgentConfig: agentYAML},
				ping:  "0 10000",
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("osapi")},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal(install.Step{
					Behavior: "file", Method: "update", Item: bin, Changed: false,
				}, r.Steps[0])
			},
		},
		{
			// The guard of a step reads at most 1 MiB of a file; a binary
			// is larger, so the install streams it.
			name: "when the step reads a binary over the read limit of its guard, it reads it whole",
			host: host{
				files: map[string]string{
					bin: strings.Repeat("a", 1<<20+1), install.AgentConfig: agentYAML,
				},
				ping: "0 10000", guard: true,
			},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi-agent"}, r.Restarted)
			},
		},
		{
			name: "when the staged binary is over the read limit of the guard, the step copies it",
			host: host{
				files: map[string]string{
					install.Staged:          big,
					install.AgentConfig:     agentYAML,
					install.UnsignedSetting: "",
				},
				ping: "0 10000", guard: true,
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf(big)},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.True(r.Steps[0].Changed)
			},
		},
		{
			name: "when the later restart of the agent fails, it is the error",
			host: host{
				files: withConfig, ping: "0 10000", later: true,
				fail: map[string]error{"systemd-run": errBoom},
			},
			in: install.UpdateInput{Components: agent, Binary: bin, Restart: true},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "restart the agent later")
			},
		},
		{
			name: "when the staged binary has another SHA-256, it is the error and the binary stays",
			host: host{
				files: map[string]string{install.Staged: "other", install.AgentConfig: agentYAML},
				ping:  "0 10000", fs: kept,
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("osapi 1.1.0")},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.EqualError(err, "the binary of the upgrade has the SHA-256 "+sumOf("other")+
					", not "+sumOf("osapi 1.1.0"))
				data, rerr := kept.ReadFile(bin)
				s.Require().NoError(rerr)
				s.Equal("osapi", string(data))
			},
		},
		{
			name: "when the staged file is not a Go binary, it is refused and the binary stays",
			host: host{
				files: map[string]string{install.Staged: "text", install.AgentConfig: agentYAML},
				ping:  "0 10000", fs: text, buildInfo: buildinfo.Read,
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("text")},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(err, "the binary of the upgrade is not an osapi binary")
				data, rerr := text.ReadFile(bin)
				s.Require().NoError(rerr)
				s.Equal("osapi", string(data))
			},
		},
		{
			name: "when the staged osapi is for another CPU, it is refused and the binary stays",
			host: host{
				files: map[string]string{install.Staged: "other", install.AgentConfig: agentYAML},
				ping:  "0 10000", fs: other,
				buildInfo: build("github.com/osapi-io/osapi", "linux", "riscv64"),
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("other")},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(
					err,
					"the binary of the upgrade is osapi for linux/riscv64, not for linux/"+
						runtime.GOARCH,
				)
				data, rerr := other.ReadFile(bin)
				s.Require().NoError(rerr)
				s.Equal("osapi", string(data))
			},
		},
		{
			name: "when the agent staged no binary, it is the error",
			host: host{files: withConfig, ping: "0 10000"},
			in:   install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("osapi")},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read the binary of the upgrade")
			},
		},
		{
			name: "when the binary cannot be written, it is the error",
			host: host{
				files: map[string]string{
					install.Staged:          "osapi 1.1.0",
					install.AgentConfig:     agentYAML,
					install.UnsignedSetting: "",
				},
				ping: "0 10000", fs: failingOn(avfs.FnRename, "/usr/local/bin/"),
			},
			in: install.UpdateInput{
				Components: agent, Binary: bin, SHA256: sumOf("osapi 1.1.0"),
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "copy the binary of the upgrade")
			},
		},
		{
			name: "when the range of ping does not hold the group, it widens it",
			host: host{files: withConfig, ping: "0 10"},
			in:   install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(got, "sysctl.create:0 999")
			},
		},
		{
			name: "when the range of ping is above the group, it widens it down",
			host: host{files: withConfig, ping: "1000 2000"},
			in:   install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(got, "sysctl.create:999 2000")
			},
		},
		{
			name: "when the install names behaviors, it writes the enabled list",
			host: host{files: withConfig, ping: "0 10000"},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Privileged: []string{"sysctl", "install"},
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(got, "file.deploy:"+privileged.EnabledPath)
			},
		},
		{
			name: "when NATS runs with static users, the controller gets no credentials",
			host: host{files: map[string]string{natsCert: "c", controllerKey: "pub"}},
			in: install.UpdateInput{
				Components: []install.Part{install.Controller}, Binary: bin,
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.NotContains([]string(*got),
					"file.deploy:/var/lib/osapi/controller/nats-auth/controller.creds")
			},
		},
		{
			name: "when it installs the controller beside NATS, NATS gets the key of the controller",
			host: host{files: natsReady, ping: "0 2147483647", deployed: deployed},
			in: install.UpdateInput{
				Components: []install.Part{install.Controller}, Binary: bin,
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.before(got, "unit.start:controller", "file.deploy:"+natsKey)
				s.Equal("cred", deployed[natsKey])
				s.Equal("osapi-nats:osapi-nats 0644", deployed[natsKey+"#owner"])
			},
		},
		{
			name: "when the controller does not make its key, the install fails",
			host: host{files: map[string]string{natsCert: "c"}},
			in: install.UpdateInput{
				Components: []install.Part{install.Controller}, Binary: bin,
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorIs(err, install.ErrControllerNotReady)
				s.NotContains([]string(*got), "file.deploy:"+natsKey)
			},
		},
		{
			name: "when the user of the signer is not made, it is the error",
			host: host{
				files: natsReady,
				fail:  map[string]error{"user.create:osapi-signer": errBoom},
			},
			in: install.UpdateInput{
				Components: []install.Part{install.Controller}, Binary: bin,
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorIs(err, errBoom)
				s.NotContains([]string(*got), "dir.set:"+install.SignerDir)
			},
		},
		{
			name: "when the key of the controller cannot be read, it is the error",
			host: host{files: natsReady},
			readFile: func(_ context.Context, dir string, _ string) ([]byte, error) {
				if dir == install.SignerDir {
					return nil, errBoom
				}

				return []byte("cred"), nil
			},
			in: install.UpdateInput{
				Components: []install.Part{install.Controller}, Binary: bin,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the host has no NATS, the controller gets no copy of its key for it",
			host: host{},
			in: install.UpdateInput{
				Components: []install.Part{install.Controller}, Binary: bin,
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.NotContains([]string(*got), "file.deploy:"+natsKey)
			},
		},
		{
			name: "when the agent is new, its config has the join string and the labels",
			host: host{ping: "0 10000", changed: map[string]bool{"file.deploy": true}},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Join: "nats://hub:4222",
				Labels: map[string]string{"group": "web"},
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(got, "file.deploy:"+install.AgentConfig)
			},
		},
		{
			name: "when the agent is new and has a tracing endpoint, its config sends its traces there",
			host: host{
				ping: "0 10000", changed: map[string]bool{"file.deploy": true},
				deployed: traced,
			},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Join: "nats://hub:4222",
				Tracing: "collector.example.com:4317",
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(traced[install.AgentConfig], "telemetry:\n    tracing:\n"+
					"        enabled: true\n        exporter: otlp\n"+
					"        otlp_endpoint: collector.example.com:4317\n")
				s.NotContains(traced[install.AgentConfig], "tls:")
			},
		},
		{
			name: "when a host gets each component with a tracing endpoint, each config sends its traces there",
			host: host{
				files: natsReady, ping: "0 2147483647",
				changed: map[string]bool{"file.deploy": true}, deployed: tracedAll,
			},
			in: install.UpdateInput{
				Components: all, Binary: bin, URL: "https://ops.example.com",
				Join: "nats://hub:4222", Tracing: "hub.example.com:4317", TracingTLS: true,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				for _, path := range []string{
					install.NATSConfig, install.ControllerConfig, install.AgentConfig,
				} {
					s.Contains(tracedAll[path], "otlp_endpoint: hub.example.com:4317\n")
				}
			},
		},
		{
			name: "when the units load the TLS files as credentials, each config of a server names them",
			host: host{
				files: natsReady, ping: "0 2147483647",
				changed: map[string]bool{"file.deploy": true}, deployed: credentialed,
			},
			in: install.UpdateInput{
				Components: all, Binary: bin, URL: "https://ops.example.com",
				Join: "nats://hub:4222", Credentials: []string{"api", "nats"},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(credentialed[install.NATSConfig], "        tls:\n"+
					"            cert_file: /run/credentials/osapi-nats.service/nats.crt\n"+
					"            key_file: /run/credentials/osapi-nats.service/nats.key\n")
				s.Contains(credentialed[install.ControllerConfig], "        tls:\n"+
					"            cert_file: /run/credentials/osapi-controller.service/api.crt\n"+
					"            enabled: true\n"+
					"            key_file: /run/credentials/osapi-controller.service/api.key\n")
				s.Contains(credentialed[install.ControllerConfig], "        tls:\n"+
					"            cert_file: /run/credentials/osapi-controller.service/nats.crt\n"+
					"            key_file: /run/credentials/osapi-controller.service/nats.key\n")
				s.Contains(credentialed[install.ControllerConfig], "            type: creds\n"+
					"        urls:\n"+
					"            - tls://ops.example.com:4222\n")
				s.NotContains(credentialed[install.AgentConfig], "/run/credentials")
			},
		},
		{
			name: "when the config of NATS is not a YAML map, the credentials do not change it",
			host: host{files: map[string]string{
				natsCreds: "creds", install.NATSConfig: "- a list\n",
			}},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin,
				Credentials: []string{"nats"},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "parse "+install.NATSConfig)
			},
		},
		{
			name: "when NATS has a config, the credentials go in it beside its keys",
			host: host{
				files: map[string]string{
					natsCreds: "creds", install.NATSConfig: "nats:\n    kv:\n        ttl: 24h\n",
				},
				changed: map[string]bool{"file.deploy": true}, deployed: credentialedKept,
			},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin,
				Credentials: []string{"api", "nats"},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal("# Written by osapi install.\nnats:\n    kv:\n        ttl: 24h\n"+
					"    server:\n        tls:\n"+
					"            cert_file: /run/credentials/osapi-nats.service/nats.crt\n"+
					"            key_file: /run/credentials/osapi-nats.service/nats.key\n",
					credentialedKept[install.NATSConfig])
			},
		},
		{
			name: "when NATS has a config that names other credentials, it names those of the units",
			host: host{
				files: map[string]string{
					natsCreds: "creds", install.NATSConfig: "nats:\n    server:\n        tls:\n" +
						"            cert_file: /run/credentials/osapi-nats.service/tls.crt\n" +
						"            key_file: /run/credentials/osapi-nats.service/tls.key\n",
				},
				changed: map[string]bool{"file.deploy": true}, deployed: credentialedMoved,
			},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin,
				Credentials: []string{"nats"},
			},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(credentialedMoved[install.NATSConfig],
					"            cert_file: /run/credentials/osapi-nats.service/nats.crt\n"+
						"            key_file: /run/credentials/osapi-nats.service/nats.key\n")
				s.True(r.Changed)
			},
		},
		{
			name: "when the collector takes TLS, the config of the agent has its TLS",
			host: host{
				ping: "0 10000", changed: map[string]bool{"file.deploy": true},
				deployed: tracedTLS,
			},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Join: "nats://hub:4222",
				Tracing: "hub.example.com:4317", TracingTLS: true,
				TracingServerName: "hub.example.com", TracingCAFile: "/etc/ssl/collector.pem",
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(tracedTLS[install.AgentConfig], "        tls:\n"+
					"            ca_file: /etc/ssl/collector.pem\n"+
					"            enabled: true\n"+
					"            server_name: hub.example.com\n")
			},
		},
		{
			name: "when the config of the agent cannot be read, it is an error",
			host: host{files: map[string]string{"/etc/osapi": "a file"}},
			in:   install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read "+install.AgentConfig)
			},
		},
		{
			name: "when the enabled list cannot be read, it is an error",
			host: host{files: map[string]string{
				install.AgentConfig: agentYAML, privileged.EnabledPath + "/x": "",
			}},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read "+privileged.EnabledPath)
			},
		},
		{
			name: "when the credentials of NATS cannot be read, it is an error",
			host: host{files: map[string]string{natsAuthDirFile: ""}},
			in: install.UpdateInput{
				Components: []install.Part{install.Controller}, Binary: bin,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read the credentials of NATS")
			},
		},
		{
			name: "when the copy of the credentials of NATS cannot be read, it is an error",
			host: host{files: map[string]string{natsCopyDirFile: ""}},
			in: install.UpdateInput{
				Components: []install.Part{install.Controller}, Binary: bin,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read the credentials of NATS")
			},
		},
		{
			name: "when the host has the config of the agent, a join string is refused",
			host: host{files: withConfig},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Join: secret.Value("nats://hub:4222"),
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrJoinHasConfig)
			},
		},
		{
			name: "when the config of the agent has no join string and no NATS of its own, it is refused",
			host: host{files: map[string]string{install.AgentConfig: "agent: {}\n"}},
			in:   install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrConfigNoJoin)
				s.ErrorContains(err, "give the agent a ca_file or a fingerprint")
			},
		},
		{
			name: "when the config of the agent has an osapi:// join and no NATS of its own, it is refused",
			host: host{files: map[string]string{
				install.AgentConfig: "agent: {join: 'osapi://controller.example.com:8080?token=t&fp=SHA256:00'}\n",
			}},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrConfigNoJoin)
			},
		},
		{
			name: "when the config of the agent has its own ca_file and credentials, it is kept",
			host: host{ping: "0 10", files: map[string]string{
				install.AgentConfig: "agent: {nats: {tls: {ca_file: /etc/osapi/ca.pem}, " +
					"auth: {type: creds, creds_file: /etc/osapi/agent.creds}}}\n",
			}},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the config of the agent has its own fingerprint and credentials, it is kept",
			host: host{ping: "0 10", files: map[string]string{
				install.AgentConfig: "agent: {nats: {tls: {fingerprint: 'SHA256:" +
					strings.Repeat("0", 64) + "'}, " +
					"auth: {type: creds, creds_file: /etc/osapi/agent.creds}}}\n",
			}},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the host is of the Cluster spec, the config of the agent is its NATS " +
				"settings and the keys of the spec, with no other key",
			host: host{
				files: map[string]string{
					install.AgentConfig: "agent: {join: \"tls://nats.example.com:4222?token=t\", " +
						"labels: {group: db}, nats: {client_name: hub, host: hub}, max_jobs: 2, mine: true}\n",
				},
				ping:     "0 2147483647",
				deployed: deployed,
			},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Managed: true,
				Labels: map[string]string{"group": "web"},
				AgentKeys: map[string]any{
					"agent.max_jobs": 8.0, "agent.facts.interval": "5m",
					"agent.facts.disabled": []any{"docker"},
				},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal("# Written by osapi install.\nagent:\n"+
					"    facts:\n        disabled:\n            - docker\n        interval: 5m\n"+
					"    join: tls://nats.example.com:4222?token=t\n"+
					"    labels:\n        group: web\n"+
					"    max_jobs: 8\n"+
					"    nats:\n        client_name: hub\n"+
					"    pki:\n        key_dir: /var/lib/osapi/agent/pki\n",
					deployed[install.AgentConfig])
			},
		},
		{
			name: "when the Cluster spec has the tracing of the install, the config has the block that the install writes",
			host: host{files: withConfig, ping: "0 2147483647", deployed: deployed},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Managed: true,
				AgentKeys: map[string]any{
					"telemetry.tracing.enabled":         true,
					"telemetry.tracing.exporter":        "otlp",
					"telemetry.tracing.otlp_endpoint":   "hub.example.com:4317",
					"telemetry.tracing.tls.enabled":     true,
					"telemetry.tracing.tls.server_name": "hub.example.com",
					"telemetry.tracing.tls.ca_file":     "/etc/ssl/collector.pem",
				},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				_, got, _ := strings.Cut(deployed[install.AgentConfig], "telemetry:\n")
				s.Equal("    tracing:\n        enabled: true\n        exporter: otlp\n"+
					"        otlp_endpoint: hub.example.com:4317\n        tls:\n"+
					"            ca_file: /etc/ssl/collector.pem\n            enabled: true\n"+
					"            server_name: hub.example.com\n", got)
			},
		},
		{
			name: "when the controller is of the Cluster spec, its config keeps its NATS settings",
			host: host{
				files: withMap(natsReady, install.ControllerConfig,
					"controller: {nats: {client_name: hub, auth: {type: user_pass, username: c}}, "+
						"api: {port: 9090, host: 192.0.2.9}}\n"),
				ping: "0 2147483647", deployed: deployed,
			},
			in: install.UpdateInput{
				Components: []install.Part{install.Controller}, Binary: bin, Managed: true,
				ControllerKeys: map[string]any{"controller.api.job_timeout": "5m"},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				got := deployed[install.ControllerConfig]
				s.Contains(got, "    nats:\n        auth:\n            type: user_pass\n"+
					"            username: c\n        client_name: hub\n")
				s.Contains(got, "        job_timeout: 5m\n")
				s.Contains(got, "        port: 9090\n")
				s.NotContains(got, "192.0.2.9")
			},
		},
		{
			name: "when a controller of the Cluster spec has no config, it keeps the NATS " +
				"settings of the new config",
			host: host{files: natsReady, ping: "0 2147483647", deployed: deployed},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS, install.Controller}, Binary: bin,
				Managed: true,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(deployed[install.ControllerConfig],
					"    nats:\n        auth:\n            creds_file: ")
			},
		},
		{
			name: "when the keys break a rule of the whole config, it is ErrConfig",
			host: host{files: withConfig, ping: "0 2147483647"},
			in: install.UpdateInput{
				Components: agent,
				Binary:     bin,
				Managed:    true,
				AgentKeys: map[string]any{
					"agent.metrics.tls.cert_file": "/etc/osapi/tls/agent.crt",
				},
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorIs(err, install.ErrConfig)
				s.ErrorContains(err, install.AgentConfig+" from the Cluster spec")
				s.NotContains([]string(*got), "file.deploy:"+install.AgentConfig)
			},
		},
		{
			name: "when a key of the spec breaks a rule of the config, it is ErrConfig, an " +
				"invalid input, and the step exits with the code of one",
			host: host{files: withConfig, ping: "0 2147483647"},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Managed: true,
				AgentKeys: map[string]any{"agent.max_jobs": 0},
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorIs(err, install.ErrConfig)
				s.ErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(err, "agent.max_jobs")
				s.NotContains([]string(*got), "file.deploy:"+install.AgentConfig)
				// The broker names exit 3 invalid, and Escalate gives
				// ErrInvalid back: a 400 of the route, an ended key.
				var end interface{ StepExitCode() int }
				s.Require().ErrorAs(privileged.StepFailed(err), &end)
				s.Equal(3, end.StepExitCode())
			},
		},
		{
			name: "when a key of the spec is not of its type, it is an error",
			host: host{files: withConfig, ping: "0 2147483647"},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Managed: true,
				AgentKeys: map[string]any{"agent.max_jobs": "many"},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrConfig)
				s.ErrorContains(err, "config.agent: agent.max_jobs is not of the type int")
			},
		},
		{
			name: "when the controller is of the Cluster spec and a key breaks a rule, it is ErrConfig",
			host: host{files: natsReady, ping: "0 2147483647"},
			in: install.UpdateInput{
				Components: []install.Part{install.Controller}, Binary: bin, Managed: true,
				ControllerKeys: map[string]any{"controller.api.job_timeout": "soon"},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrConfig)
			},
		},
		{
			name: "when a key is of the NATS connection, a secret, another component or no " +
				"key, the rule of a key refuses it, and the kept settings stay",
			host: host{files: withConfig, ping: "0 2147483647"},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Managed: true,
				AgentKeys: map[string]any{
					"agent.nats.client_name": "evil", "agent.join": "nats://evil:4222",
					"controller.api.port": 1, "agent.nope": "x",
				},
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				for _, key := range []string{
					"agent.nats.client_name", "agent.join", "controller.api.port", "agent.nope",
				} {
					s.ErrorContains(err, "agent_keys["+key+"]")
				}
				s.ErrorContains(err, "agent_config_key")
				s.NotContains([]string(*got), "file.deploy:"+install.AgentConfig)
			},
		},
		{
			name: "when a secret of the controller is not a reference, it is ErrConfig",
			host: host{files: natsReady, ping: "0 2147483647"},
			in: install.UpdateInput{
				Components: []install.Part{install.Controller}, Binary: bin, Managed: true,
				ControllerKeys: map[string]any{
					"controller.client.security.bearer_token": "a-token",
				},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrConfig)
				s.ErrorContains(err, "bearer_token is a secret: give a reference")
			},
		},
		{
			name: "when NATS is of the Cluster spec, its config keeps its auth and takes the keys",
			host: host{
				files: withMap(natsReady, install.NATSConfig,
					"nats: {server: {auth: {type: operator}, metrics: {port: 9093}}}\n"),
				ping: "0 2147483647", deployed: deployed,
			},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin, Managed: true,
				NATSKeys: map[string]any{"nats.server.metrics.port": 9094},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				got := deployed[install.NATSConfig]
				s.Contains(got, "        auth:\n            type: operator\n")
				s.Contains(got, "            port: 9094\n")
				s.NotContains(got, "9093")
			},
		},
		{
			name: "when the host has its own address, store and certificate of NATS, a run of the " +
				"Cluster spec keeps them, and each URL has the host of the spec and the port of the file",
			host: host{
				files: withMap(natsReady, install.NATSConfig,
					"nats: {registry: {bucket: hosts}, server: {host: 192.0.2.10, port: 4223, "+
						"url: \"tls://old.example.com:4223\", store_dir: /srv/nats, "+
						"tls: {cert_file: /etc/osapi/tls/nats.crt, key_file: /etc/osapi/tls/nats.key}}}\n"),
				ping: "0 2147483647", deployed: deployed,
			},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS, install.Controller}, Binary: bin,
				Managed: true, URL: "https://ops.example.com",
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal("# Written by osapi install.\nnats:\n"+
					"    registry:\n        bucket: hosts\n"+
					"    server:\n        host: 192.0.2.10\n"+
					"        key_dir: /var/lib/osapi/nats/pki\n        port: 4223\n"+
					"        store_dir: /srv/nats\n        tls:\n"+
					"            cert_file: /etc/osapi/tls/nats.crt\n"+
					"            key_file: /etc/osapi/tls/nats.key\n"+
					"        url: tls://ops.example.com:4223\n", deployed[install.NATSConfig])
				s.Contains(deployed[install.ControllerConfig],
					"        urls:\n            - tls://ops.example.com:4223\n")
			},
		},
		{
			name: "when a key of the spec cuts the agent from the cluster, the rule of a key " +
				"refuses it, and the name of the host stays",
			host: host{
				files: map[string]string{install.AgentConfig: "agent: {join: " +
					"\"tls://nats.example.com:4222?token=t\", hostname: web-1}\n"},
				ping: "0 2147483647",
			},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Managed: true,
				AgentKeys: map[string]any{"agent.hostname": "web"},
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorContains(err, "agent_keys[agent.hostname]")
				s.ErrorContains(err, "agent_config_key")
				s.NotContains([]string(*got), "file.deploy:"+install.AgentConfig)
			},
		},
		{
			name: "when NATS is on another host, the controller gets its files with their " +
				"fingerprints only, and connects to the URL of NATS",
			host: host{ping: "0 2147483647", deployed: deployed},
			in: install.UpdateInput{
				Components: controller, Binary: bin, URL: "https://ops.example.com",
				NATSURL: "tls://192.0.2.10:4222", NATSAuth: natsFiles,
			},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal("creds-of-the-controller", deployed[natsCopy])
				s.Equal("osapi-controller:osapi-admin 0640", deployed[natsCopy+"#owner"])
				s.Equal("seed-of-the-agents", deployed[natsSeedCopy])
				s.Equal("PEM of NATS", deployed[natsCA])
				s.Equal("osapi-controller:osapi-controller 0644", deployed[natsCA+"#owner"])
				got := deployed[install.ControllerConfig]
				s.Contains(got, "        url: https://ops.example.com\n")
				s.Contains(got, "    nats:\n        auth:\n            creds_file: "+natsCopy+"\n"+
					"            type: creds\n"+
					"        tls:\n            ca_file: "+natsCA+"\n            enabled: true\n"+
					"        urls:\n            - tls://192.0.2.10:4222\n")
				s.Contains(got, "        signing_key_file: "+natsSeedCopy+"\n"+
					"        urls:\n            - tls://192.0.2.10:4222\n")
				fingerprints := map[string]string{}
				for _, st := range r.Steps {
					if st.Fingerprint != "" {
						fingerprints[st.Item] = st.Fingerprint
					}
				}
				s.Equal(map[string]string{
					natsCopy:     sumOf("creds-of-the-controller")[:16],
					natsSeedCopy: sumOf("seed-of-the-agents")[:16],
					natsCA:       sumOf("PEM of NATS")[:16],
				}, fingerprints)
			},
		},
		{
			name: "when the operator gives NATS its certificate, the controller has TLS and no ca_file",
			host: host{ping: "0 2147483647", deployed: deployed},
			in: install.UpdateInput{
				Components: controller, Binary: bin, URL: "https://ops.example.com",
				NATSURL: "tls://nats.example.com:4222", NATSAuth: `{"controller.creds":"c"}`,
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Contains(
					deployed[install.ControllerConfig],
					"        tls:\n            enabled: true\n",
				)
				s.NotContains(deployed[install.ControllerConfig], "ca_file")
				s.NotContains([]string(*got), "file.deploy:"+natsCA)
			},
		},
		{
			name: "when the controller is on another host, NATS listens for each host at its URL",
			host: host{files: natsReady, deployed: deployed},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin,
				NATSURL: "tls://192.0.2.10:4222",
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(deployed[install.NATSConfig], "        host: 0.0.0.0\n")
				s.Contains(deployed[install.NATSConfig], "        url: tls://192.0.2.10:4222\n")
			},
		},
		{
			name: "when a second run has new credentials of NATS, the controller restarts",
			host: host{
				files: map[string]string{
					install.BinarySum:        binSum,
					install.ControllerConfig: "controller: {}\n",
				},
				state:   "running",
				enabled: true,
				changed: map[string]bool{"file.deploy:" + natsCopy: true},
			},
			in: install.UpdateInput{
				Components: controller, Binary: bin, NATSURL: "tls://192.0.2.10:4222",
				NATSAuth: natsFiles,
			},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi-controller"}, r.Restarted)
			},
		},
		{
			name: "when a second run has the next certificate of NATS, the controller restarts",
			host: host{
				files: map[string]string{install.BinarySum: binSum},
				state: "running", enabled: true,
				changed: map[string]bool{"file.deploy:" + natsCA: true},
			},
			in: install.UpdateInput{
				Components: controller, Binary: bin, NATSURL: "tls://192.0.2.10:4222",
				NATSAuth: natsFiles,
			},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi-controller"}, r.Restarted)
			},
		},
		{
			name: "when a second run has the same files of NATS, nothing restarts",
			host: host{
				files: map[string]string{
					install.BinarySum: binSum,
				},
				state:   "running",
				enabled: true,
			},
			in: install.UpdateInput{
				Components: controller, Binary: bin, NATSURL: "tls://192.0.2.10:4222",
				NATSAuth: natsFiles,
			},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Empty(r.Restarted)
			},
		},
		{
			name: "when the files of NATS are not a JSON object, it fails with no content",
			in: install.UpdateInput{
				Components: controller, Binary: bin, NATSURL: "tls://192.0.2.10:4222",
				NATSAuth: "creds-of-the-controller",
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.NotErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(err, "the files of NATS are not a JSON object")
				s.NotContains(err.Error(), "creds-of")
			},
		},
		{
			name: "when the files of NATS have one that the controller does not take, it fails",
			in: install.UpdateInput{
				Components: controller, Binary: bin, NATSURL: "tls://192.0.2.10:4222",
				NATSAuth: `{"controller.creds":"c","../../etc/shadow":"x"}`,
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.NotErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(err, "the files of NATS have ../../etc/shadow")
				s.NotContains([]string(*got), "file.deploy:"+natsCopy)
			},
		},
		{
			name: "when the files of NATS have no credentials of the controller, it fails",
			in: install.UpdateInput{
				Components: controller, Binary: bin, NATSURL: "tls://192.0.2.10:4222",
				NATSAuth: `{"agent-signing.nk":"x"}`,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.NotErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(err, "the files of NATS have no controller.creds")
			},
		},
		{
			name: "when a file of NATS cannot be written, it is the error",
			host: host{fail: map[string]error{"file.deploy:" + natsCA: errBoom}},
			in: install.UpdateInput{
				Components: controller, Binary: bin, NATSURL: "tls://192.0.2.10:4222",
				NATSAuth: natsFiles,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when a controller of the Cluster spec has NATS on another host, it keeps where " +
				"NATS is and the copies of its files",
			host: host{
				files: map[string]string{
					natsCopy: "c",
					install.ControllerConfig: "controller: {join: {urls: [\"tls://192.0.2.10:4222\"]}, " +
						"nats: {urls: [\"tls://192.0.2.10:4222\"], auth: {type: creds, creds_file: " +
						natsCopy + "}, tls: {enabled: true, ca_file: " + natsCA + "}}}\n",
				},
				ping: "0 2147483647", deployed: deployed,
			},
			in: install.UpdateInput{
				Components: controller, Binary: bin, Managed: true, URL: "https://ops.example.com",
				ControllerKeys: map[string]any{"controller.api.job_timeout": "5m"},
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				cfg := deployed[install.ControllerConfig]
				s.Contains(cfg, "        job_timeout: 5m\n")
				s.Contains(cfg, "        signing_key_file: "+natsSeedCopy+"\n"+
					"        urls:\n            - tls://192.0.2.10:4222\n")
				s.Contains(cfg, "            ca_file: "+natsCA+"\n")
				s.NotContains(cfg, "tls://ops.example.com")
				s.NotContains([]string(*got), "file.deploy:"+natsCopy)
			},
		},
		{
			name: "when NATS of the Cluster spec has the controller on another host, it keeps its address",
			host: host{
				files: withMap(natsReady, install.NATSConfig,
					"nats: {server: {host: 0.0.0.0, url: \"tls://192.0.2.10:4222\"}}\n"),
				deployed: deployed,
			},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin, Managed: true,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(deployed[install.NATSConfig], "        host: 0.0.0.0\n")
				s.Contains(deployed[install.NATSConfig], "        url: tls://192.0.2.10:4222\n")
			},
		},
		{
			name: "when a controller of the Cluster spec has NATS on another host and no config, it " +
				"is ErrConfig",
			in: install.UpdateInput{Components: controller, Binary: bin, Managed: true},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorIs(err, install.ErrConfig)
				s.ErrorContains(err, install.ControllerConfig+" is not there")
				s.ErrorContains(err, "run osapi cluster apply")
				s.NotContains([]string(*got), "file.deploy:"+install.ControllerConfig)
			},
		},
		{
			name: "when NATS of the Cluster spec has the controller on another host and no config, it " +
				"is ErrConfig",
			host: host{files: natsReady},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin, Managed: true,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrConfig)
				s.ErrorContains(err, install.NATSConfig+" is not there")
			},
		},
		{
			name: "when NATS is of the Cluster spec and its config does not parse, it is an error",
			host: host{files: map[string]string{install.NATSConfig: "nats: [\n"}},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin, Managed: true,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "parse "+install.NATSConfig)
			},
		},
		{
			name: "when NATS is of the Cluster spec and its config cannot be read, it is an error",
			host: host{files: map[string]string{"/etc/osapi": "a file"}},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin, Managed: true,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read "+install.NATSConfig)
			},
		},
		{
			name: "when the config of the agent does not parse, it is an error",
			host: host{files: map[string]string{install.AgentConfig: "agent: [\n"}},
			in:   install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read "+install.AgentConfig)
			},
		},
		{
			name: "when the agent has neither a join string nor a config, it is refused",
			in:   install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrNoJoin)
			},
		},
		{
			name: "when the agent has no config and an osapi:// join string, it is refused",
			in: install.UpdateInput{
				Components: agent, Binary: bin,
				Join: "osapi://controller.example.com:8080?token=t&fp=SHA256:00",
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrJoinNotNATS)
			},
		},
		{
			name: "when the binary is not there, it is an error",
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: "/nosuch",
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read the binary")
			},
		},
		{
			name: "when the config of NATS has static users and a certificate, it waits for none",
			host: host{files: map[string]string{install.NATSConfig: "nats:\n  server:\n" +
				"    auth: {type: user_pass}\n    tls: {cert_file: /etc/nats.crt}\n"}},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the config of NATS is not YAML, it is an error",
			host: host{files: map[string]string{install.NATSConfig: "nats: ["}},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "parse "+install.NATSConfig)
			},
		},
		{
			name: "when the config of NATS cannot be read, it is an error",
			host: host{files: map[string]string{install.NATSConfig + "/x": ""}},
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read "+install.NATSConfig)
			},
		},
		{
			name: "when NATS does not make its files, it is an error",
			in: install.UpdateInput{
				Components: []install.Part{install.NATS}, Binary: bin,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrNATSNotReady)
			},
		},
		{
			name: "when the enabled list names no behavior, it is refused",
			host: host{files: withConfig},
			in: install.UpdateInput{
				Components: agent, Binary: bin, Privileged: []string{"nosuch"},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "no behavior nosuch")
			},
		},
		{
			name: "when SELinux is enabled and the module is not loaded, it writes and loads it, " +
				"also when it is longer than the content of a step",
			host:   host{files: withConfig, ping: "0 10", selinux: "on", fs: module},
			policy: func() (string, error) { return longModule, nil },
			in:     install.UpdateInput{Components: agent, Binary: bin},
			spansFunc: func(spans []sdktrace.ReadOnlySpan) {
				s.Contains(byName(spans)["file.write"],
					attribute.String("file.path", install.PolicyFile))
			},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(got, "semodule-i:"+install.StageDir+"/osapi.cil")
				s.NotContains([]string(*got), "file.deploy:"+install.PolicyFile)
				data, rerr := module.ReadFile(install.PolicyFile)
				s.Require().NoError(rerr)
				s.Equal(longModule, string(data))
				info, serr := module.Stat(install.PolicyFile)
				s.Require().NoError(serr)
				s.Equal(fs.FileMode(0o644), info.Mode().Perm())
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: install.PolicyFile, Changed: true,
				})
				s.Contains(r.Steps, install.Step{
					Behavior: "selinux", Method: "update", Item: "osapi", Changed: true,
				})
				// The install labels each file of the trust that the host has.
				i := slices.IndexFunc(*got, func(c string) bool {
					return strings.HasPrefix(c, "restorecon:-R -F ")
				})
				s.Require().GreaterOrEqual(i, 0)
				s.Contains((*got)[i], install.PolicyFile)
				s.Contains((*got)[i], install.NATSStoreDir)
			},
		},
		{
			name: "when restorecon does not label the files of the trust, it is the error",
			host: host{
				files: withConfig, ping: "0 10", selinux: "on",
				fail: map[string]error{"restorecon": errBoom},
			},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "restorecon "+install.NATSStoreDir)
				s.ErrorContains(err, ": boom")
			},
		},
		{
			name: "when the install has no agent on a host with the module, it labels the files " +
				"of the trust",
			host: host{
				files: map[string]string{install.PolicyFile: "(module)\n"},
				ping:  "0 10", selinux: "loaded", deployed: map[string]string{},
			},
			in: install.UpdateInput{
				Components: controller, Binary: bin, URL: "https://ops.example.com",
				NATSURL: "tls://192.0.2.10:4222", NATSAuth: natsFiles,
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				i := slices.IndexFunc(*got, func(c string) bool {
					return strings.HasPrefix(c, "restorecon:-R -F ")
				})
				s.Require().GreaterOrEqual(i, 0)
				s.Contains((*got)[i], install.ControllerKeyDir)
				s.Contains((*got)[i], install.PolicyFile)
			},
		},
		{
			name: "when the install has no agent on a host with no module, it labels nothing",
			host: host{
				files: map[string]string{install.PolicyFile: "(module)\n"},
				ping:  "0 10", selinux: "on", deployed: map[string]string{},
			},
			in: install.UpdateInput{
				Components: controller, Binary: bin, URL: "https://ops.example.com",
				NATSURL: "tls://192.0.2.10:4222", NATSAuth: natsFiles,
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.False(slices.ContainsFunc(*got, func(c string) bool {
					return strings.HasPrefix(c, "restorecon:")
				}))
			},
		},
		{
			name: "when the install has no agent and restorecon fails, it is the error",
			host: host{
				files: map[string]string{install.PolicyFile: "(module)\n"},
				ping:  "0 10", selinux: "loaded", deployed: map[string]string{},
				fail: map[string]error{"restorecon": errBoom},
			},
			in: install.UpdateInput{
				Components: controller, Binary: bin, URL: "https://ops.example.com",
				NATSURL: "tls://192.0.2.10:4222", NATSAuth: natsFiles,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "restorecon "+install.ControllerKeyDir)
				s.ErrorContains(err, ": boom")
			},
		},
		{
			name: "when the install has no agent and the store of modules cannot be read, it " +
				"is the error",
			host: host{
				files: map[string]string{install.PolicyFile: "(module)\n"},
				ping:  "0 10", selinux: "badstore", deployed: map[string]string{},
			},
			in: install.UpdateInput{
				Components: controller, Binary: bin, URL: "https://ops.example.com",
				NATSURL: "tls://192.0.2.10:4222", NATSAuth: natsFiles,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read /var/lib/selinux/minimum/active/modules")
			},
		},
		{
			name: "when the module is loaded and its file is the same, it does not load it again",
			host: host{
				files: map[string]string{
					install.AgentConfig: agentYAML, install.PolicyFile: "(module)\n",
				},
				ping: "0 10", selinux: "loaded",
			},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.NotContains([]string(*got), "semodule-i:"+install.StageDir+"/osapi.cil")
				s.Contains(r.Steps, install.Step{
					Behavior: "selinux", Method: "update", Item: "osapi",
				})
			},
		},
		{
			name: "when the module is loaded and its file differs, it loads it again",
			host: host{
				files: map[string]string{
					install.AgentConfig: agentYAML, install.PolicyFile: "(old)\n",
				},
				ping: "0 10", selinux: "loaded",
			},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(got, "semodule-i:"+install.StageDir+"/osapi.cil")
			},
		},
		{
			name: "when a load failed, the next install loads the module again",
			host: host{
				files: map[string]string{
					install.AgentConfig: agentYAML, install.PolicyFile: "(old)\n",
				},
				ping: "0 10", selinux: "loaded",
				failOnce: map[string]error{"semodule-i": errBoom},
			},
			policy: func() (string, error) { return "(module)\n", nil },
			retry:  true,
			in:     install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(got, "semodule-i:"+install.StageDir+"/osapi.cil")
			},
		},
		{
			name: "when the stage of the module cannot be made, it is an error",
			host: host{
				files: map[string]string{install.AgentConfig: agentYAML, install.StageDir: "x"},
				ping:  "0 10", selinux: "on",
			},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "make "+install.StageDir)
			},
		},
		{
			name: "when the staged module cannot be written, it is an error",
			host: host{
				files: map[string]string{
					install.AgentConfig: agentYAML, install.StageDir + "/osapi.cil" + "/x": "",
				},
				ping: "0 10", selinux: "on",
			},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorContains(err, "write "+install.StageDir+"/osapi.cil")
				s.NotContains([]string(*got), "file.deploy:"+install.PolicyFile)
			},
		},
		{
			name: "when the store of SELinux cannot be read, it is an error",
			host: host{files: withConfig, ping: "0 10", selinux: "badstore"},
			in:   install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read /var/lib/selinux/minimum/active/modules")
			},
		},
		{
			name:   "when the module cannot be made, it is the error",
			host:   host{files: withConfig, ping: "0 10", selinux: "on"},
			policy: func() (string, error) { return "", errBoom },
			in:     install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the file of the module cannot be written, it is the error",
			host: host{
				files: map[string]string{
					install.AgentConfig: agentYAML, install.PolicyFile + "/x": "",
				},
				ping: "0 10", selinux: "on",
			},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "write "+install.PolicyFile)
			},
		},
		{
			name: "when semodule does not load the module, it is the error",
			host: host{
				files: withConfig, ping: "0 10", selinux: "on",
				fail: map[string]error{"semodule-i": errBoom},
			},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "semodule -i "+install.StageDir+"/osapi.cil"+": boom")
			},
		},
		{
			name:   "when AppArmor is enabled and the profile is not loaded, it writes and loads it",
			host:   host{files: withConfig, ping: "0 10", apparmor: "on"},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				// The profile is longer than a step of managedfile takes, so the
				// install writes it itself.
				s.NotContains([]string(*got), "file.deploy:"+install.ProfileFile)
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: install.ProfileFile, Changed: true,
				})
				s.has(got, "apparmor_parser-r:"+install.ProfileFile)
				s.before(got, "apparmor_parser-r:"+install.ProfileFile, "unit.start")
				s.Contains(r.Steps, install.Step{
					Behavior: "apparmor", Method: "update", Item: "osapi-agent", Changed: true,
				})
			},
		},
		{
			name: "when the profile is loaded and its file is the same, it does not load it again",
			host: host{
				files: map[string]string{
					install.AgentConfig: agentYAML, install.ProfileFile: "(module)\n",
				},
				ping: "0 10", apparmor: "loaded",
			},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.NotContains([]string(*got), "apparmor_parser-r:"+install.ProfileFile)
				s.Contains(r.Steps, install.Step{
					Behavior: "apparmor", Method: "update", Item: "osapi-agent",
				})
			},
		},
		{
			name: "when the file of the profile is the same and the kernel lost it, it loads it again",
			host: host{
				files: map[string]string{
					install.AgentConfig: agentYAML, install.ProfileFile: "(module)\n",
				},
				ping: "0 10", apparmor: "on",
			},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(got, "apparmor_parser-r:"+install.ProfileFile)
			},
		},
		{
			name:   "when the list of AppArmor profiles cannot be read, it is an error",
			host:   host{files: withConfig, ping: "0 10", apparmor: "badlist"},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read /sys/kernel/security/apparmor/profiles")
			},
		},
		{
			name:   "when the profile cannot be written, it is the error",
			host:   host{files: withConfig, ping: "0 10", apparmor: "on"},
			policy: func() (string, error) { return "", errBoom },
			in:     install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the file of the profile cannot be written, it is the error",
			host: host{
				files: map[string]string{
					install.AgentConfig: agentYAML, install.ProfileFile + "/x": "",
				},
				ping: "0 10", apparmor: "on",
			},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorContains(err, "write "+install.ProfileFile)
				s.NotContains([]string(*got), "apparmor_parser-r:"+install.ProfileFile)
			},
		},
		{
			name: "when apparmor_parser does not load the profile, it is the error",
			host: host{
				files: withConfig, ping: "0 10", apparmor: "on",
				fail: map[string]error{"apparmor_parser-r": errBoom},
			},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "apparmor_parser -r "+install.ProfileFile+": boom")
			},
		},
		{
			name: "when SELinux and AppArmor are enabled, it loads the policies of the binary",
			host: host{files: withConfig, ping: "0 10", selinux: "on", apparmor: "on"},
			in:   install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(
					got,
					"semodule-i:"+install.StageDir+"/osapi.cil",
					"apparmor_parser-r:"+install.ProfileFile,
				)
			},
		},
		{
			name:     "when the collectors of the binary cannot be listed, it is the error",
			host:     host{files: withConfig, ping: "0 10", apparmor: "on"},
			specsErr: errBoom,
			in:       install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the range of ping is not two numbers, it is an error",
			host: host{files: withConfig, ping: "x"},
			in:   install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "not two numbers")
			},
		},
		{
			name: "when the range of ping is not numbers, it is an error",
			host: host{files: withConfig, ping: "a b"},
			in:   install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "invalid syntax")
			},
		},
		{
			name: "when the configs set maps of resources, each unit has its directives in its slice, " +
				"systemd-analyze verify takes them first, and the install reads each back after the restart",
			host: host{
				fs: limited, files: limitedFiles, ping: "0 2147483647", deployed: deployedLimits,
				changed: map[string]bool{"file.deploy:" + componentSlice: true},
				show: map[string]string{
					"osapi-nats.service":       "MemoryHigh=536870912\n",
					"osapi-controller.service": "CPUWeight=50\n",
					"osapi-agent.service":      "IOWeight=200\nMemoryHigh=4294967296\n",
					"osapi-work.slice":         "TasksMax=64\n",
				},
			},
			facts: func() {
				install.SetHostFacts(8<<30, "v2", []string{"cpu", "io", "memory"}, 255, nil)
			},
			spansFunc: func(spans []sdktrace.ReadOnlySpan) {
				names := byName(spans)
				s.Contains(names["install.verify"], attribute.StringSlice("osapi.install.units",
					[]string{
						"osapi.slice", "osapi-work.slice", "osapi-privileged.socket",
						"osapi-privileged@.service", "osapi-rescue-boot.service",
						"osapi-rescue@.service", "osapi-netplan-check@.service",
						"osapi-agent.service",
					}))
				s.Contains(names["install.readback"], attribute.Int("osapi.install.limits", 5))
				s.Contains(
					names["install.readback"],
					attribute.Int("osapi.install.limits_differ", 2),
				)
			},
			in: install.UpdateInput{Components: all, Binary: bin},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Contains(deployedLimits["unit:nats"], "\nSlice=osapi.slice\nMemoryHigh=512M\n"+
					"LogNamespace=osapi\nEnvironment=GOMEMLIMIT=483183820\n\n[Install]")
				s.Contains(deployedLimits["unit:controller"],
					"\nSlice=osapi.slice\nCPUWeight=100\nLogNamespace=osapi\n\n")
				s.Contains(
					deployedLimits["unit:signer"],
					"\nSlice=osapi.slice\nLogNamespace=osapi\n\n",
				)
				s.Contains(deployedLimits["unit:agent"], "\nSlice=osapi.slice\nIOWeight=200\n"+
					"MemoryHigh=50%\nLogNamespace=osapi\nEnvironment=GOMEMLIMIT=3865470566\n\n")
				s.Contains(deployedLimits["unit:rescue-boot"], "\nSlice=osapi.slice\n")
				s.NotContains(deployedLimits["unit:rescue-boot"], "LogNamespace")
				s.Contains(deployedLimits["unit:privileged@"], "\nSlice=osapi-work.slice\n")
				s.Equal(
					"# Written by osapi install.\n[Unit]\nDescription=osapi components\n\n[Slice]\n",
					deployedLimits[componentSlice],
				)
				s.Equal("# Written by osapi install.\n[Unit]\n"+
					"Description=osapi calls and steps of the root broker\n\n[Slice]\nTasksMax=64\n",
					deployedLimits[workSlice])
				s.has(
					got,
					"systemd-analyze:verify",
					"systemd-analyze.unit:osapi-privileged.socket",
					"systemd-analyze.unit:osapi-privileged@.service",
					"file.deploy:"+componentSlice,
					"systemctl:daemon-reload",
					"unit.create:nats",
					"systemctl.show:osapi-nats.service",
					"systemctl.show:osapi-agent.service",
					"systemctl.show:osapi-work.slice",
				)
				s.Less(slices.Index([]string(*got), "systemd-analyze:verify"),
					slices.Index([]string(*got), "unit.create:agent"))
				s.Equal([]install.Limit{
					{
						Unit:      "osapi-nats.service",
						Directive: "MemoryHigh",
						Set:       "512M",
						Read:      "536870912",
					},
					{
						Unit:      "osapi-controller.service",
						Directive: "CPUWeight",
						Set:       "100",
						Read:      "50",
						Differs:   "set 100, read 50",
					},
					{Unit: "osapi-agent.service", Directive: "IOWeight", Set: "200", Read: "200"},
					{
						Unit: "osapi-agent.service", Directive: "MemoryHigh", Set: "50%",
						Read: "4294967296",
					},
					{
						Unit: "osapi-work.slice", Directive: "TasksMax", Set: "64", Read: "64",
						Differs: "the host has no pids controller",
					},
				}, r.Limits)
				data, err := limited.ReadFile(initsys.AgentLimits)
				s.Require().NoError(err)
				s.JSONEq(
					`[{"unit":"osapi-agent.service","directive":"IOWeight","set":"200","read":"200"},`+
						`{"unit":"osapi-agent.service","directive":"MemoryHigh","set":"50%","read":"4294967296"},`+
						`{"unit":"osapi-work.slice","directive":"TasksMax","set":"64","read":"64",`+
						`"differs":"the host has no pids controller"}]`,
					string(data),
				)
				data, err = limited.ReadFile(initsys.NATSLimits)
				s.Require().NoError(err)
				s.JSONEq(`[{"unit":"osapi-nats.service","directive":"MemoryHigh","set":"512M",`+
					`"read":"536870912"}]`, string(data))
			},
		},
		{
			name: "when the configs set no map of resources, the install verifies the units, reads back " +
				"nothing, and the limits of each component are empty",
			host: host{fs: unlimited, files: withConfig, ping: "0 2147483647"},
			in:   install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Empty(r.Limits)
				s.Contains(*got, "systemd-analyze:verify")
				s.NotContains(*got, "systemctl.show:osapi-agent.service")
				data, err := unlimited.ReadFile(initsys.AgentLimits)
				s.Require().NoError(err)
				s.JSONEq(`[]`, string(data))
			},
		},
		{
			name: "when systemd-analyze verify refuses a unit, the install fails and writes no unit of it",
			host: host{
				files: withMap(natsReady, install.NATSConfig, natsLimitYAML),
				fail:  map[string]error{"systemd-analyze": errBoom},
			},
			in: install.UpdateInput{Components: []install.Part{install.NATS}, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(
					err,
					"systemd-analyze verify refuses the units osapi.slice, osapi-nats.service",
				)
				s.ErrorContains(err, "refused")
				s.NotContains(*got, "unit.create:nats")
				s.NotContains(*got, "file.deploy:"+install.NATSConfig)
			},
		},
		{
			name: "when a map of a config of the host breaks a rule, the install fails before it writes a unit",
			host: host{files: withMap(natsReady, install.NATSConfig,
				"nats: {resources: {systemd: {ExecStart: /bin/sh}}}\n")},
			in: install.UpdateInput{Components: []install.Part{install.NATS}, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				// viper reads each key in lower case.
				s.ErrorContains(err, "nats.resources.systemd of /etc/osapi/nats.yaml: "+
					"execstart is not a resource directive that osapi takes")
				s.NotContains(*got, "unit.create:nats")
			},
		},
		{
			name: "when the map of the broker breaks a rule, the install fails before it writes a unit",
			host: host{
				ping: "0 2147483647",
				files: map[string]string{install.AgentConfig: "agent: {join: " +
					"\"tls://nats.example.com:4222?token=t\", broker: {resources: {systemd: {User: root}}}}\n"},
			},
			in: install.UpdateInput{Components: agent, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorContains(err, "agent.broker.resources.systemd of "+install.AgentConfig+
					": user is not a resource directive that osapi takes")
				s.NotContains(*got, "unit.create:agent")
			},
		},
		{
			name: "when MemoryHigh is a percent and the memory of the host does not read, the install fails",
			host: host{files: withMap(natsReady, install.NATSConfig,
				"nats: {resources: {systemd: {MemoryHigh: 50%}}}\n")},
			facts: func() { install.SetHostFacts(0, "", nil, 0, errBoom) },
			in:    install.UpdateInput{Components: []install.Part{install.NATS}, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "GOMEMLIMIT of osapi-nats.service")
			},
		},
		{
			name: "when gomemlimit_percent is 0, the unit has MemoryHigh and no GOMEMLIMIT",
			host: host{
				files: withMap(natsReady, install.NATSConfig, "nats: {resources: "+
					"{systemd: {MemoryHigh: 1G}, gomemlimit_percent: 0}}\n"),
				deployed: deployedNoGo,
				show:     map[string]string{"osapi-nats.service": "MemoryHigh=1073741824\n"},
			},
			in: install.UpdateInput{Components: []install.Part{install.NATS}, Binary: bin},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(deployedNoGo["unit:nats"], "\nMemoryHigh=1G\nLogNamespace=osapi\n\n")
				s.NotContains(deployedNoGo["unit:nats"], "GOMEMLIMIT")
				s.Equal([]install.Limit{
					{
						Unit:      "osapi-nats.service",
						Directive: "MemoryHigh",
						Set:       "1G",
						Read:      "1073741824",
					},
				}, r.Limits)
			},
		},
		{
			name: "when systemctl show fails, or systemd has no such directive, each directive says why it differs",
			host: host{
				files: withMap(natsReady, install.NATSConfig, natsLimitYAML),
				fail:  map[string]error{"systemctl.show": errBoom},
			},
			in: install.UpdateInput{Components: []install.Part{install.NATS}, Binary: bin},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal([]install.Limit{{
					Unit: "osapi-nats.service", Directive: "MemoryHigh", Set: "512M",
					Differs: "systemctl show failed: boom",
				}}, r.Limits)
			},
		},
		{
			name: "when the host has cgroup v1 with no memory controller and systemd 239, a memory directive " +
				"says so, and the unit logs into the default journal",
			host: host{
				files:    withMap(natsReady, install.NATSConfig, natsLimitYAML),
				show:     map[string]string{"osapi-nats.service": "MemoryHigh=536870912\n"},
				deployed: deployedOld,
			},
			facts: func() { install.SetHostFacts(8<<30, "v1", []string{"cpu", "blkio"}, 239, nil) },
			in:    install.UpdateInput{Components: []install.Part{install.NATS}, Binary: bin},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Equal("the host has no memory controller", r.Limits[0].Differs)
				s.Contains(deployedOld["unit:nats"], "\nMemoryHigh=512M\nEnvironment=GOMEMLIMIT=")
				s.NotContains(deployedOld["unit:nats"], "LogNamespace")
			},
		},
		{
			name: "when the map of the controller breaks a rule, the install fails before it writes a unit",
			host: host{files: withMap(natsReady, install.ControllerConfig,
				"controller: {resources: {systemd: {IOWeight: 0}}}\n")},
			in: install.UpdateInput{Components: controller, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorContains(err, "controller.resources.systemd of "+install.ControllerConfig)
				s.NotContains(*got, "unit.create:controller")
			},
		},
		{
			name: "when a unit for systemd-analyze verify does not write, the install fails",
			host: host{fs: noTmp, files: withMap(natsReady, install.NATSConfig, natsLimitYAML)},
			in:   install.UpdateInput{Components: []install.Part{install.NATS}, Binary: bin},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorContains(err, "verify the units")
				s.NotContains(*got, "systemd-analyze:verify")
			},
		},
		{
			name: "when the limits of a component do not write, it is the error",
			host: host{
				fs:    readOnly,
				files: withMap(natsReady, install.NATSConfig, natsLimitYAML),
				show:  map[string]string{"osapi-nats.service": "MemoryHigh=536870912\n"},
			},
			in: install.UpdateInput{Components: []install.Part{install.NATS}, Binary: bin},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "write "+initsys.NATSLimits)
			},
		},
	}
	fails := make([]updateRow, 0, 32)
	for _, name := range []string{
		"group.create", "group.get", "user.create", "dir.set", "file.deploy", "unit.create",
		"unit.update", "unit.enable", "unit.start", "unit.restart", "sysctl.get",
		"sysctl.create",
	} {
		fails = append(fails, updateRow{
			name: "when " + name + " fails, it is the error",
			host: host{
				files: withConfig, ping: "0 10", fail: map[string]error{name: errBoom},
			},
			in: install.UpdateInput{Components: agent, Binary: bin, Restart: true},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		})
	}
	for _, tc := range []struct {
		fail string
		c    install.Part
	}{
		{"group.create:osapi-admin", install.NATS},
		{"group.create:osapi-admin", install.Controller},
		{"group.create:osapi-admin", install.Agent},
		{"file.deploy:/var/lib/osapi/controller/nats-auth/controller.creds", install.Controller},
		{"file.deploy:" + privileged.EnabledPath, install.Agent},
		{"unit.enable:rescue-boot", install.Agent},
		{"file.deploy:" + install.NATSConfig, install.NATS},
		{"unit.enable:nats", install.NATS},
		{"dir.set:/var/lib/osapi/agent", install.Agent},
		{"file.deploy:" + install.BinarySum, install.Agent},
	} {
		fails = append(fails, updateRow{
			name: "when " + tc.fail + " fails, it is the error",
			host: host{files: natsReady, ping: "0 10", fail: map[string]error{tc.fail: errBoom}},
			in: install.UpdateInput{
				Components: []install.Part{tc.c}, Binary: bin, Join: "nats://hub:4222",
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		})
	}
	for _, name := range []string{
		"group.create", "group.get", "user.create", "dir.set", "file.deploy", "unit.create",
	} {
		for _, c := range []install.Part{install.NATS, install.Controller} {
			fails = append(fails, updateRow{
				name: "when " + name + " fails for " + string(c) + ", it is the error",
				host: host{files: natsReady, fail: map[string]error{name: errBoom}},
				in:   install.UpdateInput{Components: []install.Part{c}, Binary: bin},
				validateFunc: func(_ install.Result, _ *calls, err error) {
					s.ErrorIs(err, errBoom)
				},
			})
		}
	}

	fails = append(fails, updateRow{
		name: "when the credentials of NATS cannot be copied, it is the error",
		host: host{files: natsReady},
		readFile: func(context.Context, string, string) ([]byte, error) {
			return nil, errBoom
		},
		in: install.UpdateInput{Components: []install.Part{install.Controller}, Binary: bin},
		validateFunc: func(_ install.Result, _ *calls, err error) {
			s.ErrorIs(err, errBoom)
		},
	})

	// key is build key 2, whose signature osapi cluster apply wrote beside the
	// binary at the install, and other is a key that root did not pin.
	key, err := buildkey.Load(context.Background(), memfs.New(), "/keys")
	s.Require().NoError(err)
	otherKey, err := buildkey.Load(context.Background(), memfs.New(), "/other")
	s.Require().NoError(err)
	// signature is the signature of the fleet of sum by build key number, as
	// the agent gives it to the step.
	signatureAt := func(number int, sum string, at time.Time) string {
		sig, err := buildkey.Sign(context.Background(), types.BuildSignature{
			Key: number, SHA256: sum, SignedBy: "alice", SignedAt: at,
			Extensions: []types.BuildModule{},
		}, key.Sign)
		s.Require().NoError(err)
		data, err := json.Marshal(sig)
		s.Require().NoError(err)

		return string(data)
	}
	signature := func(number int, sum string) string {
		return signatureAt(number, sum, time.Time{})
	}
	// pinned is a host whose signature beside the binary names build key 2
	// with pub.
	pinned := func(pub []byte) map[string]string {
		data, err := json.Marshal(types.BuildSignature{Key: 2, PublicKey: pub})
		s.Require().NoError(err)

		return map[string]string{
			install.Staged: "osapi 1.1.0", install.AgentConfig: agentYAML,
			install.BinarySignature: string(data),
		}
	}
	newSum := sumOf("osapi 1.1.0")
	signedFS, unpinnedFS, otherPathFS, olderFS := memfs.New(), memfs.New(), memfs.New(),
		memfs.New()
	tests = append(tests,
		updateRow{
			name: "when the build key beside the binary signed the staged binary, root puts " +
				"it in place",
			host: host{files: pinned(key.PublicKey()), ping: "0 10000", fs: signedFS, later: true},
			in: install.UpdateInput{
				Components: agent, Binary: bin, SHA256: newSum, Signature: signature(2, newSum),
			},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.True(r.Replaced)
				s.has(got, "plan:install --dry-run --json --agent")
				data, err := signedFS.ReadFile(bin)
				s.Require().NoError(err)
				s.Equal("osapi 1.1.0", string(data))
			},
		},
		updateRow{
			name: "when the host has no signature beside the binary, root refuses the upgrade " +
				"before its plan, and the binary stays",
			host: host{
				files: map[string]string{
					install.Staged: "osapi 1.1.0", install.AgentConfig: agentYAML,
				},
				ping: "0 10000", fs: unpinnedFS, later: true,
			},
			in: install.UpdateInput{
				Components: agent, Binary: bin, SHA256: newSum, Signature: signature(2, newSum),
			},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorIs(err, install.ErrUntrusted)
				s.ErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(err, "read "+install.BinarySignature)
				s.NotContains([]string(*got), "plan:install --dry-run --json --agent")
				data, err := unpinnedFS.ReadFile(bin)
				s.Require().NoError(err)
				s.Equal("osapi", string(data))
			},
		},
		updateRow{
			name: "when the signature beside the binary has no build key, root refuses the upgrade",
			host: host{
				files: withMap(pinned(nil), install.BinarySignature, "{}"), ping: "0 10000",
			},
			in: install.UpdateInput{
				Components: agent, Binary: bin, SHA256: newSum, Signature: signature(2, newSum),
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrUntrusted)
				s.ErrorContains(err, install.BinarySignature+" has no build key")
			},
		},
		updateRow{
			name: "when the step has no signature of the staged binary, root refuses the upgrade",
			host: host{files: pinned(key.PublicKey()), ping: "0 10000"},
			in:   install.UpdateInput{Components: agent, Binary: bin, SHA256: newSum},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrUntrusted)
				s.ErrorContains(err, "the step has no signature of the binary")
			},
		},
		updateRow{
			name: "when another build key signed the staged binary, root refuses the upgrade",
			host: host{files: pinned(key.PublicKey()), ping: "0 10000"},
			in: install.UpdateInput{
				Components: agent, Binary: bin, SHA256: newSum, Signature: signature(3, newSum),
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrUntrusted)
				s.ErrorContains(err, "build key 3 signed the binary, not build key 2")
			},
		},
		updateRow{
			name: "when the pinned key did not make the signature, root refuses the upgrade",
			host: host{files: pinned(otherKey.PublicKey()), ping: "0 10000"},
			in: install.UpdateInput{
				Components: agent, Binary: bin, SHA256: newSum, Signature: signature(2, newSum),
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrUntrusted)
				s.ErrorContains(err, "build key 2 did not sign the build")
			},
		},
		updateRow{
			name: "when the signature is of another binary, root refuses the upgrade",
			host: host{files: pinned(key.PublicKey()), ping: "0 10000"},
			in: install.UpdateInput{
				Components: agent, Binary: bin, SHA256: newSum,
				Signature: signature(2, sumOf("other")),
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrUntrusted)
				s.ErrorContains(err, "the signature is of the SHA-256 "+sumOf("other"))
			},
		},
		updateRow{
			name: "when the pinned key signed the staged binary before the pinned build, root " +
				"refuses the upgrade, and the binary stays",
			host: host{
				files: withMap(pinned(key.PublicKey()), install.BinarySignature, func() string {
					data, err := json.Marshal(types.BuildSignature{
						Key: 2, PublicKey: key.PublicKey(),
						SignedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
					})
					s.Require().NoError(err)

					return string(data)
				}()),
				ping: "0 10000", fs: olderFS,
			},
			in: install.UpdateInput{
				Components: agent, Binary: bin, SHA256: newSum,
				Signature: signatureAt(2, newSum, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)),
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrUntrusted)
				s.ErrorContains(err, "signed the binary before the build of "+
					install.BinarySignature)
				data, err := olderFS.ReadFile(bin)
				s.Require().NoError(err)
				s.Equal("osapi", string(data))
			},
		},
		updateRow{
			name: "when the upgrade names another path than the binary, root refuses it " +
				"and writes nothing there",
			host: host{
				files: withMap(pinned(key.PublicKey()), privileged.EnabledPath, "dns\n"),
				ping:  "0 10000", fs: otherPathFS,
			},
			in: install.UpdateInput{
				Components: agent, Binary: install.UnsignedSetting, SHA256: newSum,
				Signature: signature(2, newSum),
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(err, "copies the binary of an upgrade only to "+install.Binary)
				_, err = otherPathFS.Stat(install.UnsignedSetting)
				s.ErrorIs(err, fs.ErrNotExist)
			},
		},
	)

	upgradedLater, refusedLater := memfs.New(), memfs.New()
	tests = append(tests,
		updateRow{
			name: "when the agent runs the upgrade, the broker plans a copy of the staged bytes " +
				"that only root can write, puts the same bytes in place and stops for the new broker",
			host: host{
				files: map[string]string{
					install.Staged: "osapi 1.1.0", install.AgentConfig: agentYAML,
					install.UnsignedSetting: "",
				},
				ping: "0 10000", fs: upgradedLater, later: true,
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("osapi 1.1.0")},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.True(r.Replaced)
				s.Equal([]install.Step{
					{Behavior: "file", Method: "update", Item: bin, Changed: true},
				}, r.Steps)
				s.has(got, "plan:install --dry-run --json --agent")
				s.NotContains([]string(*got), "unit.start:agent")
				data, err := upgradedLater.ReadFile(bin)
				s.Require().NoError(err)
				s.Equal("osapi 1.1.0", string(data))
				_, err = upgradedLater.Stat(install.PlanDir)
				s.ErrorIs(err, fs.ErrNotExist)
			},
		},
		updateRow{
			name: "when a pending migration of the staged binary stops the agent, the broker " +
				"refuses the upgrade before it puts the binary in place",
			host: host{
				files: map[string]string{
					install.Staged: "osapi 1.1.0", install.AgentConfig: agentYAML,
					install.UnsignedSetting: "",
				},
				ping: "0 10000", fs: refusedLater, later: true,
				plan: `{"migrations":[{"number":1,"name":"move-agent","state":"pending",` +
					`"stops":["osapi-agent"]}]}`,
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("osapi 1.1.0")},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.ErrorIs(err, install.ErrUpgradeStops)
				s.ErrorContains(err, "move-agent")
				s.False(r.Replaced)
				data, err := refusedLater.ReadFile(bin)
				s.Require().NoError(err)
				s.Equal("osapi", string(data))
			},
		},
		updateRow{
			name: "when the plan of the staged binary fails, the broker refuses the upgrade",
			host: host{
				files: map[string]string{
					install.Staged: "osapi 1.1.0", install.AgentConfig: agentYAML,
					install.UnsignedSetting: "",
				},
				ping: "0 10000", later: true, fail: map[string]error{"plan": errBoom},
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("osapi 1.1.0")},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "the plan of the binary of the upgrade")
			},
		},
		updateRow{
			name: "when the plan of the staged binary is not JSON, the broker refuses the upgrade",
			host: host{
				files: map[string]string{
					install.Staged: "osapi 1.1.0", install.AgentConfig: agentYAML,
					install.UnsignedSetting: "",
				},
				ping: "0 10000", later: true, plan: "not json",
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("osapi 1.1.0")},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "the plan of the binary of the upgrade")
			},
		},
	)

	// moveKey moves the key of the tests, and stops the controller.
	moveKey := func(apply migration.Func) *migration.Migration {
		plan, move := migration.Move(migration.File{From: oldKey, To: newKey, Mode: 0o600})
		if apply == nil {
			apply = move
		}

		return migration.Define(1, "move-key", "v0.4.0", "Move the key", plan, apply,
			migration.Stops("osapi-controller"))
	}
	failing := func(context.Context, migration.Host) ([]migration.Change, error) {
		return nil, errBoom
	}
	migrated, skipped, failed := memfs.New(), memfs.New(), memfs.New()
	// acmeStore is a migration of an extension, which runs in its own unit.
	acmeStore := migration.Define(1, "acme.move-store", "v1.2.0", "Move the store", nil, nil,
		migration.Reads("/var/lib/acme/old.db"), migration.Writes("/var/lib/acme/store/*"))
	acmeFS := memfs.New()
	acmeStore.By = "github.com/acme/osapi-store/migrations"
	acmeAll := migration.Define(1, "acme.move-all", "v1.2.0", "Move each file", nil, nil,
		migration.Writes("*"))
	acmeAll.By = acmeStore.By
	// guardedFS is the filesystem of a host that the guard of the step
	// install holds.
	guardedFS := memfs.New()
	tests = append(tests,
		updateRow{
			name: "when a migration is pending, it stops its unit, moves the file, writes the " +
				"ledger and its span before the services start",
			migrations: []*migration.Migration{moveKey(nil)},
			host: host{
				files: withMap(natsReady, oldKey, "secret-key-bytes"), ping: "0 2147483647",
				fs:      migrated,
				changed: map[string]bool{"unit.stop": true, "unit.start": true},
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			spansFunc: func(spans []sdktrace.ReadOnlySpan) {
				s.Contains(byName(spans)["install.migrate"],
					attribute.String(install.AttrMigration, "move-key"))
				s.Contains(byName(spans)["install.migrate"], attribute.Int(install.AttrNumber, 1))
				// No span has the content of the file that the migration moved.
				for _, sp := range spans {
					for _, a := range sp.Attributes() {
						s.NotContains(a.Value.String(), "secret-key-bytes")
					}
				}
			},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Less(slices.Index([]string(*got), "unit.stop:controller"),
					slices.Index([]string(*got), "unit.create:nats"))
				s.Require().Len(r.Migrations, 1)
				s.Equal("ran", r.Migrations[0].State)
				s.Equal("v0.4.0", r.Migrations[0].Build)
				s.Equal([]string{oldKey + ": move to " + newKey}, r.Migrations[0].Changes)
				s.Contains(r.Steps, install.Step{
					Behavior: "install", Method: "migrate", Item: "move-key", Changed: true,
				})
				b, err := avfs.ReadFile(migrated, newKey)
				s.Require().NoError(err)
				s.Equal("secret-key-bytes", string(b))
				s.NotContains(fmt.Sprint(r), "secret-key-bytes")
				l, err := migration.ReadLedger(migrated, migration.LedgerFile)
				s.Require().NoError(err)
				s.True(l.Done("move-key"))
				info, err := migrated.Stat(migration.LedgerFile)
				s.Require().NoError(err)
				s.Equal(fs.FileMode(0o644), info.Mode().Perm())
			},
		},
		updateRow{
			name:       "when the ledger has a migration with the result ok, it does not run it again",
			migrations: []*migration.Migration{moveKey(failing)},
			host: host{
				files: withMap(withMap(natsReady, oldKey, "key"), migration.LedgerFile,
					`{"rows":[{"name":"move-key","number":1,"result":"ok"}]}`),
				ping: "0 2147483647", fs: skipped,
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Empty(r.Migrations)
				s.NotContains([]string(*got), "unit.stop:controller")
			},
		},
		updateRow{
			name: "when a migration fails, the install stops, the ledger has the error, its unit " +
				"stays stopped and a unit of a migration that ran starts again",
			migrations: []*migration.Migration{
				migration.Define(
					1,
					"stop-signer",
					"v0.4.0",
					"Stop the signer",
					func(context.Context, migration.Host) ([]migration.Change, error) { return nil, nil },
					func(context.Context, migration.Host) ([]migration.Change, error) { return nil, nil },
					migration.Stops("osapi-signer"),
				),
				migration.Define(2, "move-key", "v0.4.0", "Move the key", failing, failing,
					migration.Stops("osapi-controller")),
			},
			host: host{
				files: natsReady, ping: "0 2147483647", fs: failed,
				changed: map[string]bool{"unit.stop": true, "unit.start": true},
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.ErrorContains(err, "the migration 0002 move-key: boom")
				// The controller reads the failed migration back from the error.
				read, ok := install.FailedMigration(err.Error())
				s.True(ok)
				s.Equal("move-key", read.Name)
				s.Equal(
					[]string{"ran", "failed"},
					[]string{r.Migrations[0].State, r.Migrations[1].State},
				)
				s.Equal("boom", r.Migrations[1].Why)
				s.has(got, "unit.stop:signer", "unit.stop:controller", "unit.start:signer")
				s.NotContains([]string(*got), "unit.start:controller")
				s.NotContains([]string(*got), "unit.create:nats")
				l, err := migration.ReadLedger(failed, migration.LedgerFile)
				s.Require().NoError(err)
				last, _ := l.Last("move-key")
				s.Equal("boom", last.Result)
			},
		},
		updateRow{
			name:       "when the ledger does not read, the install stops before it changes a unit",
			migrations: []*migration.Migration{moveKey(nil)},
			host: host{
				files: withMap(natsReady, migration.LedgerFile, "{"), ping: "0 2147483647",
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorContains(err, "read the ledger of the migrations")
				s.NotContains([]string(*got), "unit.create:nats")
			},
		},
		updateRow{
			name:       "when a unit of a migration does not stop, the migration fails",
			migrations: []*migration.Migration{moveKey(nil)},
			host: host{
				files: withMap(natsReady, oldKey, "key"), ping: "0 2147483647",
				fail: map[string]error{"unit.stop": errBoom},
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "the migration 0001 move-key: stop osapi-controller")
				s.Equal("failed", r.Migrations[0].State)
			},
		},
		updateRow{
			name:       "when the directory of the ledger cannot be made, the migration fails",
			migrations: []*migration.Migration{moveKey(nil)},
			host: host{
				files: natsReady, ping: "0 2147483647",
				fs: failingOn(avfs.FnMkdirAll, filepath.Dir(migration.LedgerFile)),
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "make the directory of the ledger")
			},
		},
		updateRow{
			name: "when the directory of the plan of the upgrade that stays cannot be " +
				"removed, the broker refuses the upgrade",
			host: host{
				files: map[string]string{
					install.Staged: "osapi 1.1.0", install.AgentConfig: agentYAML,
					install.UnsignedSetting: "",
				},
				ping: "0 10000", later: true, fs: failingOn(avfs.FnRemoveAll, install.PlanDir),
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("osapi 1.1.0")},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "remove the directory of the plan of the upgrade")
			},
		},
		updateRow{
			name: "when the directory of the plan of the upgrade cannot be made, the broker " +
				"refuses the upgrade",
			host: host{
				files: map[string]string{
					install.Staged: "osapi 1.1.0", install.AgentConfig: agentYAML,
					install.UnsignedSetting: "",
				},
				ping: "0 10000", later: true, fs: failingOn(avfs.FnMkdirAll, install.PlanDir),
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("osapi 1.1.0")},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "make the directory of the plan of the upgrade")
			},
		},
		updateRow{
			name: "when the copy of the plan of the upgrade cannot be written, the broker " +
				"refuses the upgrade",
			host: host{
				files: map[string]string{
					install.Staged: "osapi 1.1.0", install.AgentConfig: agentYAML,
					install.UnsignedSetting: "",
				},
				ping: "0 10000", later: true, fs: failingOn(avfs.FnOpenFile, install.PlanDir+"/"),
			},
			in: install.UpdateInput{Components: agent, Binary: bin, SHA256: sumOf("osapi 1.1.0")},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "copy the binary of the upgrade to plan it")
			},
		},
		updateRow{
			name: "when a migration of an extension is pending, the install loads the policy, then " +
				"runs it in a transient unit of its own domain that writes only what it declares",
			migrations: []*migration.Migration{acmeStore},
			host: host{
				files:    natsReady,
				ping:     "0 2147483647",
				selinux:  "on",
				apparmor: "on",
				unitOut:  `[{"path":"/var/lib/acme/old.db","does":"move to /var/lib/acme/store/db"}]`,
				fs:       acmeFS,
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				run := slices.IndexFunc([]string(*got), func(c string) bool {
					return strings.HasPrefix(c, "systemd-run.read:")
				})
				s.Require().GreaterOrEqual(run, 0)
				unit := (*got)[run]
				s.Contains(unit, "--property=SELinuxContext=system_u:system_r:"+
					"osapi_call_acme_move_store_migrate_t:s0")
				s.Contains(unit, "--property=AppArmorProfile=osapi-call-acme.move-store-migrate")
				// The old file of Reads is removed, and the new directory of
				// Writes is made before the unit runs.
				s.Contains(unit, "--property=ReadWritePaths=-/var/lib/acme ")
				s.Contains(unit, "--property=ReadWritePaths=-/var/lib/acme/store ")
				info, err := acmeFS.Stat("/var/lib/acme/store")
				s.Require().NoError(err)
				s.True(info.IsDir())
				s.Contains(unit, "--property=ProtectSystem=strict")
				s.Contains(unit, bin+" agent privileged migrate acme.move-store")
				s.Less(slices.Index([]string(*got), "semodule-i:"+install.StageDir+"/osapi.cil"),
					run)
				s.Equal([]string{"/var/lib/acme/old.db: move to /var/lib/acme/store/db"},
					r.Migrations[0].Changes)
			},
		},
		updateRow{
			name: "when the step install runs through its guard, it makes the directory that " +
				"a migration of an extension writes, and the unit runs the migration",
			migrations: []*migration.Migration{acmeStore},
			host: host{
				files:   natsReady,
				ping:    "0 2147483647",
				guard:   true,
				fs:      guardedFS,
				unitOut: `[{"path":"/var/lib/acme/old.db","does":"move to /var/lib/acme/store/db"}]`,
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				info, err := guardedFS.Stat("/var/lib/acme/store")
				s.Require().NoError(err)
				s.True(info.IsDir())
				s.Contains(
					strings.Join(*got, "\n"),
					bin+" agent privileged migrate acme.move-store",
				)
				s.Equal("ran", r.Migrations[0].State)
			},
		},
		updateRow{
			name: "when a migration of an extension writes each path, its unit can write " +
				"from the root, an absolute path that systemd takes",
			migrations: []*migration.Migration{acmeAll},
			host:       host{files: natsReady, ping: "0 2147483647", unitOut: "[]"},
			in:         install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				unit := strings.Join(*got, "\n")
				s.Contains(unit, "--property=ReadWritePaths=-/ ")
				s.NotContains(unit, "--property=ReadWritePaths=-. ")
			},
		},
		updateRow{
			name: "when the directory that a migration of an extension writes cannot be made, " +
				"the migration fails",
			migrations: []*migration.Migration{acmeStore},
			host: host{
				files: natsReady, ping: "0 2147483647",
				fs: failingOn(avfs.FnMkdirAll, "/var/lib/acme/store"),
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "make the directory /var/lib/acme/store of the migration")
				s.Equal("failed", r.Migrations[0].State)
			},
		},
		updateRow{
			name:       "when the unit of a migration of an extension fails, the migration fails",
			migrations: []*migration.Migration{acmeStore},
			host: host{
				files: natsReady, ping: "0 2147483647",
				fail: map[string]error{"systemd-run.read": errBoom},
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "run the migration in its unit")
				s.Equal("failed", r.Migrations[0].State)
			},
		},
		updateRow{
			name:       "when the unit of a migration of an extension prints no JSON, the migration fails",
			migrations: []*migration.Migration{acmeStore},
			host:       host{files: natsReady, ping: "0 2147483647", unitOut: "moved"},
			in:         install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read the changes of the migration")
			},
		},
		updateRow{
			name:       "when the policy of a migration of an extension does not load, the migration fails",
			migrations: []*migration.Migration{acmeStore},
			host: host{
				files: natsReady, ping: "0 2147483647", selinux: "on",
				fail: map[string]error{"semodule-i": errBoom},
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorIs(err, errBoom)
				s.NotContains(strings.Join(*got, "\n"), "systemd-run.read:")
			},
		},
		updateRow{
			name:       "when the AppArmor profile of a migration of an extension does not load, it fails",
			migrations: []*migration.Migration{acmeStore},
			host: host{
				files: natsReady, ping: "0 2147483647", apparmor: "on",
				fail: map[string]error{"apparmor_parser-r": errBoom},
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		updateRow{
			name:       "when the directory of the policy cannot be made, the migration fails",
			migrations: []*migration.Migration{acmeStore},
			host: host{
				files: natsReady, ping: "0 2147483647",
				fs: failingOn(avfs.FnMkdirAll, filepath.Dir(install.PolicyFile)),
			},
			in: install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "make the directory of the policy")
			},
		},
		updateRow{
			name: "when the agent runs the install, a pending migration that stops the agent is " +
				"refused before it changes a file",
			migrations: []*migration.Migration{
				migration.Define(1, "move-agent", "v0.4.0", "Move", failing, failing,
					migration.Stops("osapi-agent")),
			},
			host: host{files: natsReady, ping: "0 2147483647", later: true},
			in:   install.UpdateInput{Components: all, Binary: bin, Join: "nats://hub:4222"},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.ErrorIs(err, install.ErrMigrationThroughAgent)
				s.Empty(r.Migrations)
				s.NotContains([]string(*got), "unit.stop:agent")
			},
		},
	)

	for _, tc := range append(tests, fails...) {
		s.Run(tc.name, func() {
			// Each row sees only what its own install deployed.
			clear(deployed)
			if tc.migrations != nil {
				install.SetMigrations(tc.migrations)
			}
			install.SetWaitFor(0)
			if tc.policy != nil {
				install.SetPolicyText(tc.policy)
			}
			if tc.specsErr != nil {
				install.SetSpecs(
					func() ([]collectors.Spec, error) { return nil, tc.specsErr },
				)
			}
			if tc.readFile != nil {
				install.SetReadFile(tc.readFile)
			}
			if tc.facts != nil {
				tc.facts()
			}
			spans := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			defer otel.SetTracerProvider(previous)
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
			chain := internalbehavior.NewStep("install", "update", tc.in)
			ctx := internalbehavior.Record(context.Background(), chain)
			p, got := s.provider(tc.host)
			r, err := behavior.Call(ctx, install.Behavior, install.Update, p,
				tc.in)
			if tc.next != nil {
				s.Require().NoError(err)
				*got = nil
				r, err = behavior.Call(ctx, install.Behavior, install.Update, p,
					*tc.next)
			}
			if tc.retry {
				s.Require().ErrorIs(err, errBoom)
				*got = nil
				r, err = behavior.Call(ctx, install.Behavior, install.Update, p,
					tc.in)
			}
			s.keepsFiles(spans, chain, r, err)
			if tc.spansFunc != nil {
				tc.spansFunc(spans.Ended())
			}
			tc.validateFunc(r, got, err)
		})
	}
}

// byName is the attributes of spans, by the name of each span.
func byName(
	spans []sdktrace.ReadOnlySpan,
) map[string][]attribute.KeyValue {
	names := map[string][]attribute.KeyValue{}
	for _, sp := range spans {
		names[sp.Name()] = append(names[sp.Name()], sp.Attributes()...)
	}

	return names
}

// keepsFiles checks that no record of an install holds a file that the
// controller takes from the host of NATS: its spans, its steps, the record of
// its chain and its error.
func (s *LinuxPublicTestSuite) keepsFiles(
	spans *tracetest.SpanRecorder,
	chain *internalbehavior.Step,
	r install.Result,
	err error,
) {
	records := make([]string, 0, 3+len(spans.Ended()))
	records = append(records, fmt.Sprintf("%+v %v", r, err))
	for _, v := range []any{chain.Input, chain.Wire()} {
		data, err := json.Marshal(v)
		s.Require().NoError(err)
		records = append(records, string(data))
	}
	s.NotEmpty(spans.Ended())
	for _, sp := range spans.Ended() {
		records = append(records,
			fmt.Sprint(sp.Name(), sp.Attributes(), sp.Events(), sp.Status()))
	}
	for _, record := range records {
		for _, content := range []string{"creds-of", "seed-of", "PEM of"} {
			s.NotContains(record, content)
		}
	}
}

// signedFS has the credentials of NATS, which this binary signed, and the copy
// of the controller.
func (s *LinuxPublicTestSuite) signedFS() avfs.VFS {
	vfs := memfs.New()
	c, err := config.Decode(nil)
	s.Require().NoError(err)
	s.Require().NoError(vfs.MkdirAll(natsAuthDirFile, 0o755))
	_, err = natsauth.Operator(context.Background(), vfs, natsAuthDirFile,
		c.NATS.Server.Namespace, c.NATS)
	s.Require().NoError(err)

	return vfs
}

func (s *LinuxPublicTestSuite) TestGet() {
	all := []install.Part{install.NATS, install.Controller, install.Agent}
	// newHost has the files that NATS makes, and each write changes it.
	newHost := host{
		files: natsReady, ping: "1\t0", state: "dead",
		changed: map[string]bool{
			"group.create": true, "user.create": true, "dir.set": true,
			"file.deploy": true, "unit.create": true, "unit.enable": true,
			"unit.start": true, "sysctl.create": true,
		},
		missing: map[string]bool{"unit:nats": true, "unit:controller": true, "unit:agent": true},
	}
	// running has each component, running, of an older binary.
	running := host{
		files: map[string]string{
			natsCert: "c", natsCreds: "c", controllerKey: "pub", install.BinarySum: "nats old\n",
			install.AgentConfig: agentYAML, privileged.EnabledPath: "sysctl\n",
		},
		ping: "0 10", state: "running", enabled: true,
		changed: map[string]bool{"unit.restart": true, "file.deploy": true},
	}
	// Each unit of running is of the older binary.
	for _, u := range []string{
		"nats.service", "signer.service", "controller.service", "agent.service", "privileged.socket",
		"privileged@.service", "rescue-boot.service", "rescue@.service",
		"netplan-check@.service",
	} {
		running.files["/etc/systemd/system/osapi-"+u] = "[Unit]\n"
	}
	tests := []getRow{
		{
			name: "when the host is new, each step would change it",
			host: host{
				ping: "1 0", state: "dead",
				missing: map[string]bool{
					"osapi": true, "osapi-admin": true, "user:osapi": true, "unit:agent": true,
				},
			},
			in: install.GetInput{Components: all},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.True(r.Changed)
				s.Contains(r.Steps, install.Step{
					Behavior: "sysctl", Method: "create",
					Item: "net.ipv4.ping_group_range", Changed: true,
				})
				s.Contains(r.Steps, install.Step{
					Behavior: "service", Method: "start", Item: "agent", Changed: true,
				})
				s.NotContains([]string(*got), "file.deploy:"+install.BinarySum)
			},
		},
		{
			name: "when the host has each item, no step would change it",
			host: host{
				ping: "0 10000", state: "running", enabled: true,
				dir: directory.Entry{Exists: true, Mode: "0755", Owner: "root", Group: "root"},
				files: map[string]string{
					install.BinarySum:      "c08a7dd9a4fa6d0ba1d3e04bac93fbdb1a3c5c12b78a1a8fc7a44abc0afe8d9e\n",
					privileged.EnabledPath: "dns\n",
					install.AgentConfig:    agentYAML,
				},
			},
			in: install.GetInput{Components: []install.Part{install.Agent}},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "sysctl", Method: "create", Item: "net.ipv4.ping_group_range",
				})
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: install.AgentConfig,
				})
				s.Contains(r.Steps, install.Step{
					Behavior: "service", Method: "start", Item: "agent",
				})
			},
		},
		{
			name:   "when SELinux is enabled and the module is not loaded, the load would change it",
			host:   host{ping: "0 10", selinux: "on"},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.GetInput{Components: []install.Part{install.Agent}},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: install.PolicyFile, Changed: true,
				})
				s.Contains(r.Steps, install.Step{
					Behavior: "selinux", Method: "update", Item: "osapi", Changed: true,
				})
			},
		},
		{
			// The install copies the credentials with mode 0640: a plan
			// after it sees no change in the copy.
			name: "when the copy of the credentials is 0640, the plan does not change it",
			host: host{
				files: map[string]string{natsCreds: "cred", natsCopy: "cred", controllerKey: "pub"},
				modes: map[string]fs.FileMode{natsCopy: 0o640},
			},
			in: install.GetInput{
				Components: []install.Part{install.Controller},
			},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: natsCopy,
				})
			},
		},
		{
			name: "when the install gives TLS credentials, the plan changes the TLS keys of the config " +
				"of NATS and of the controller that the host has",
			host: host{files: map[string]string{
				install.NATSConfig:       "nats:\n    kv:\n        ttl: 24h\n",
				install.ControllerConfig: "controller:\n    api:\n        port: 8080\n",
			}},
			in: install.GetInput{
				Components:  []install.Part{install.NATS, install.Controller},
				URL:         "https://ops.example.com",
				Credentials: []string{"api", "nats"},
			},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: install.NATSConfig, Changed: true,
				})
				s.Contains(r.Steps, install.Step{
					Behavior: "file",
					Method:   "update",
					Item:     install.ControllerConfig,
					Changed:  true,
				})
			},
		},
		{
			name: "when the install gives no TLS credentials, the plan keeps the config that the host has",
			host: host{files: map[string]string{
				install.NATSConfig:       "nats:\n    kv:\n        ttl: 24h\n",
				install.ControllerConfig: "controller:\n    api:\n        port: 8080\n",
			}},
			in: install.GetInput{Components: []install.Part{install.NATS, install.Controller}},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: install.NATSConfig,
				})
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: install.ControllerConfig,
				})
			},
		},
		{
			name: "when a new binary signs the credentials again, the plan changes the copy of each " +
				"file that it signs",
			host: host{
				files: map[string]string{natsCreds: "cred", natsCopy: "cred", natsSeedCopy: "cred"},
				modes: map[string]fs.FileMode{natsCopy: 0o640, natsSeedCopy: 0o640},
				state: "running", enabled: true,
			},
			in: install.GetInput{Components: []install.Part{install.NATS, install.Controller}},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				restart := slices.Index(r.Steps, install.Step{
					Behavior: "service", Method: "restart", Item: "nats", Changed: true,
				})
				update := slices.Index(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: natsCopy, Changed: true,
				})
				s.Greater(update, restart)
				s.NotEqual(-1, restart)
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: natsSeedCopy,
				})
			},
		},
		{
			name: "when a new binary gives each role the same permissions, the plan keeps the copy",
			host: host{
				fs:    s.signedFS(),
				files: map[string]string{natsCopy: "cred"},
				modes: map[string]fs.FileMode{natsCopy: 0o640},
				state: "running", enabled: true,
			},
			in: install.GetInput{Components: []install.Part{install.NATS, install.Controller}},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "service", Method: "restart", Item: "nats", Changed: true,
				})
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: natsCopy,
				})
			},
		},
		{
			name: "when NATS does not start again, the plan keeps the copy",
			host: host{
				files: map[string]string{
					natsCreds: "cred", natsCopy: "cred", install.BinarySum: binSum,
					install.NATSConfig:                       "nats: {}\n",
					"/etc/systemd/system/osapi-nats.service": install.NATSUnit(bin),
				},
				modes: map[string]fs.FileMode{natsCopy: 0o640},
				state: "running", enabled: true,
			},
			in: install.GetInput{Components: []install.Part{install.NATS, install.Controller}},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: natsCopy,
				})
			},
		},
		{
			name: "when the files of a NATS on another host are new, the plan has the copy of each, " +
				"and the restart of the controller",
			host: host{
				files: map[string]string{
					natsCopy: "creds-of-the-controller", natsCA: "old", install.BinarySum: binSum,
				},
				modes: map[string]fs.FileMode{natsCopy: 0o640},
				state: "running", enabled: true,
			},
			in: install.GetInput{
				Components: []install.Part{install.Controller}, NATSAuth: natsFiles,
			},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				for item, changed := range map[string]bool{
					natsCopy: false, natsSeedCopy: true, natsCA: true,
				} {
					s.Contains(r.Steps, install.Step{
						Behavior: "file", Method: "update", Item: item, Changed: changed,
					})
				}
				s.Contains(r.Steps, install.Step{
					Behavior: "service", Method: "restart", Item: "controller", Changed: true,
				})
			},
		},
		{
			name: "when the files of a NATS on another host are not a JSON object, the plan fails",
			in: install.GetInput{
				Components: []install.Part{install.Controller}, NATSAuth: "creds",
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "the files of NATS are not a JSON object")
				s.NotErrorIs(err, behavior.ErrInvalid)
			},
		},
		{
			name: "when the owner of a file of NATS cannot be read, the plan fails",
			host: host{
				files:     map[string]string{natsCopy: "creds-of-the-controller"},
				modes:     map[string]fs.FileMode{natsCopy: 0o640},
				failAgain: map[string]error{"user.list:": errBoom},
			},
			in: install.GetInput{
				Components: []install.Part{install.Controller}, NATSAuth: natsFiles,
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the controller made its key beside NATS, the plan has the copy for NATS",
			host: host{files: natsReady},
			in: install.GetInput{
				Components: []install.Part{install.Controller},
			},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: natsKey, Changed: true,
				})
			},
		},
		{
			name: "when the controller did not make its key yet, the plan has no copy",
			host: host{files: map[string]string{natsCert: "c"}},
			in: install.GetInput{
				Components: []install.Part{install.Controller},
			},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.NotContains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: natsKey, Changed: true,
				})
			},
		},
		{
			name: "when the key of the controller cannot be read, the plan fails",
			host: host{files: natsReady},
			readFile: func(_ context.Context, dir string, _ string) ([]byte, error) {
				if dir == install.SignerDir {
					return nil, errBoom
				}

				return []byte("cred"), nil
			},
			in: install.GetInput{
				Components: []install.Part{install.Controller},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the install of a new host would take a step, the plan has it",
			host: newHost,
			in:   install.GetInput{Components: all},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.covers(newHost, install.UpdateInput{
					Components: all, Binary: bin, Join: "nats://hub:4222",
				}, r)
			},
		},
		{
			name: "when the install of a running host would take a step, the plan has it",
			host: running,
			in: install.GetInput{
				Components: all, Privileged: []string{"sysctl"}, Restart: true,
			},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.covers(running, install.UpdateInput{
					Components: all, Binary: bin, Privileged: []string{"sysctl"}, Restart: true,
				}, r)
				s.Contains(r.Steps, install.Step{
					Behavior: "service", Method: "restart", Item: "nats", Changed: true,
				})
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: natsCopy, Changed: true,
				})
			},
		},
		{
			name: "when the module is loaded from the same file, the load would not change it",
			host: host{
				ping: "0 10", selinux: "loaded",
				files: map[string]string{install.PolicyFile: "(module)\n"},
			},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.GetInput{Components: []install.Part{install.Agent}},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "selinux", Method: "update", Item: "osapi",
				})
			},
		},
		{
			name: "when a config has another mode, the plan sets it",
			host: host{
				ping: "0 10", state: "running", enabled: true,
				files: map[string]string{install.AgentConfig: agentYAML},
				modes: map[string]fs.FileMode{install.AgentConfig: 0o644},
			},
			in: install.GetInput{Components: []install.Part{install.Agent}},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: install.AgentConfig, Changed: true,
				})
			},
		},
		{
			name: "when the config of the agent does not decode, the plan is the error",
			host: host{
				ping: "0 10", state: "running", enabled: true,
				files: map[string]string{install.AgentConfig: brokerTypeYAML},
			},
			in: install.GetInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "the settings of the units of "+install.AgentConfig)
			},
		},
		{
			name:   "when AppArmor is enabled and the profile is not loaded, the plan loads it",
			host:   host{ping: "0 10", apparmor: "on"},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.GetInput{Components: []install.Part{install.Agent}},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "apparmor", Method: "update", Item: "osapi-agent", Changed: true,
				})
			},
		},
		{
			name:   "when the list of AppArmor profiles cannot be read, the plan is an error",
			host:   host{ping: "0 10", apparmor: "badlist"},
			policy: func() (string, error) { return "(module)\n", nil },
			in:     install.GetInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read /sys/kernel/security/apparmor/profiles")
			},
		},
		{
			name:   "when the profile cannot be written, the plan is the error",
			host:   host{ping: "0 10", apparmor: "on"},
			policy: func() (string, error) { return "", errBoom },
			in:     install.GetInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the store of SELinux cannot be read, it is an error",
			host: host{ping: "0 10", selinux: "badstore"},
			in:   install.GetInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read /var/lib/selinux/minimum/active/modules")
			},
		},
		{
			name:   "when the module cannot be made, it is the error",
			host:   host{ping: "0 10", selinux: "on"},
			policy: func() (string, error) { return "", errBoom },
			in:     install.GetInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the owner of a file is not on the host, the plan sets it",
			host: host{
				ping:    "0 10",
				files:   map[string]string{install.BinarySum: binSum},
				modes:   map[string]fs.FileMode{install.BinarySum: 0o644},
				missing: map[string]bool{"user:root": true},
			},
			in: install.GetInput{Components: all},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: install.BinarySum, Changed: true,
				})
			},
		},
		{
			name: "when the group of a file is not on the host, the plan sets it",
			host: host{
				ping:    "0 10",
				files:   map[string]string{install.BinarySum: binSum},
				modes:   map[string]fs.FileMode{install.BinarySum: 0o644},
				missing: map[string]bool{"root": true},
			},
			in: install.GetInput{Components: all},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: install.BinarySum, Changed: true,
				})
			},
		},
		{
			name: "when the sum of the binary has its owner and its mode, it stays",
			host: host{
				ping:  "0 10",
				files: map[string]string{install.BinarySum: binSum},
				modes: map[string]fs.FileMode{install.BinarySum: 0o644},
			},
			in: install.GetInput{Components: all},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "update", Item: install.BinarySum,
				})
			},
		},
		{
			name: "when the credentials of NATS cannot be read, it is an error",
			host: host{files: natsReady},
			readFile: func(context.Context, string, string) ([]byte, error) {
				return nil, errBoom
			},
			in: install.GetInput{
				Components: []install.Part{install.Controller},
			},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the group of the agent is new and the store of SELinux cannot be read, it is an error",
			host: host{ping: "0 10", selinux: "badstore", missing: map[string]bool{"osapi": true}},
			in:   install.GetInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read /var/lib/selinux/minimum/active/modules")
			},
		},
		{
			name:       "when the binary that runs is not there, it is an error",
			executable: func() (string, error) { return "/nosuch", nil },
			in:         install.GetInput{Components: []install.Part{install.NATS}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read the binary")
			},
		},
		{
			name:       "when the binary that runs cannot be found, it is an error",
			executable: func() (string, error) { return "", errBoom },
			in:         install.GetInput{Components: []install.Part{install.NATS}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "find the binary that runs")
			},
		},
		{
			name: "as the step plan, the plan takes the state of each file of the trust from " +
				"compare, and reads none",
			host: host{
				ping: "0 10", state: "running", enabled: true,
				dir: directory.Entry{Exists: true, Mode: "0755", Owner: "root", Group: "root"},
			},
			compared: map[string]install.State{
				install.ControllerKeyDir: install.Same, controllerAuthDir: install.Differs,
				install.SignerDir: install.Same, natsTLSDir: install.Absent,
				natsCopy: install.Same, controllerAuthDir + "/system.creds": install.Differs,
				natsSeedCopy: install.Same, controllerAuthDir + "/join-signing.nk": install.Same,
				controllerAuthDir + "/controller-key-signing.nk": install.Same,
				controllerAuthDir + "/account.pub":               install.Same,
				controllerAuthDir + "/operator-signing.nk":       install.Same,
				controllerAuthDir + "/account.jwt":               install.Same,
				install.NATSKeyDir + "/controller.pub":           install.Differs,
			},
			in: install.GetInput{Components: []install.Part{install.Controller}},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Subset(r.Steps, []install.Step{
					{Behavior: "directory", Method: "update", Item: install.ControllerKeyDir},
					{
						Behavior: "directory", Method: "update", Item: controllerAuthDir,
						Changed: true,
					},
					{Behavior: "file", Method: "update", Item: natsCopy},
					{
						Behavior: "file", Method: "update",
						Item: controllerAuthDir + "/system.creds", Changed: true,
					},
					{
						Behavior: "file", Method: "update",
						Item: install.NATSKeyDir + "/controller.pub", Changed: true,
					},
				})
				for _, c := range *got {
					s.NotContains(c, "dir.get:"+install.ControllerKeyDir)
				}
			},
		},
	}
	fails := make([]getRow, 0, 24)
	for _, tc := range []struct {
		what     string
		compared map[string]install.State
		in       install.GetInput
	}{
		{
			what: "a directory of the trust of NATS", compared: map[string]install.State{},
			in: install.GetInput{Components: []install.Part{install.NATS}},
		},
		{
			what: "the account of NATS",
			compared: map[string]install.State{
				install.NATSStoreDir: install.Same, install.NATSKeyDir: install.Same,
				natsTLSDir: install.Same, install.NATSKeyDir + "/jetstream": install.Same,
			},
			in: install.GetInput{Components: []install.Part{install.NATS}},
		},
		{
			what: "a directory of the trust of the controller", compared: map[string]install.State{},
			in: install.GetInput{Components: []install.Part{install.Controller}},
		},
		{
			what: "the directory of TLS of NATS",
			compared: map[string]install.State{
				install.ControllerKeyDir: install.Same, controllerAuthDir: install.Same,
				install.SignerDir: install.Same,
			},
			in: install.GetInput{Components: []install.Part{install.Controller}},
		},
		{
			what: "a copy of the credentials of NATS",
			compared: map[string]install.State{
				install.ControllerKeyDir: install.Same, controllerAuthDir: install.Same,
				install.SignerDir: install.Same, natsCopy: install.Same,
			},
			in: install.GetInput{Components: []install.Part{install.Controller}},
		},
		{
			what: "a copy of the files of a NATS on another host",
			compared: map[string]install.State{
				install.ControllerKeyDir: install.Same, controllerAuthDir: install.Same,
				install.SignerDir: install.Same,
			},
			in: install.GetInput{
				Components: []install.Part{install.Controller},
				NATSAuth:   `{"controller.creds":"c"}`,
			},
		},
	} {
		fails = append(fails, getRow{
			name: "as the step plan, when compare gave no state of " + tc.what +
				", it is the error",
			host:     host{ping: "0 10"},
			compared: tc.compared,
			in:       tc.in,
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "the step compare gave no state of")
			},
		})
	}
	fails = append(fails, getRow{
		name: "as the step plan, when the files of a NATS on another host are not a JSON " +
			"object, the plan fails",
		host: host{ping: "0 10"},
		compared: map[string]install.State{
			install.ControllerKeyDir: install.Same, controllerAuthDir: install.Same,
			install.SignerDir: install.Same,
		},
		in: install.GetInput{
			Components: []install.Part{install.Controller}, NATSAuth: "[]",
		},
		validateFunc: func(_ install.Result, _ *calls, err error) {
			s.Error(err)
			s.NotContains(err.Error(), "the step compare gave no state of")
		},
	})
	for _, name := range []string{
		"group.list", "user.list", "dir.get", "unit.list", "sysctl.get",
	} {
		for _, c := range all {
			fails = append(fails, getRow{
				name: "when " + name + " fails for " + string(c) + ", it is the error",
				host: host{ping: "0 10", fail: map[string]error{name: errBoom}},
				in:   install.GetInput{Components: []install.Part{c}},
				validateFunc: func(_ install.Result, _ *calls, err error) {
					if name == "sysctl.get" && c != install.Agent {
						s.NoError(err)

						return
					}
					s.ErrorIs(err, errBoom)
				},
			})
		}
	}

	sliceBody := string(
		initsys.SystemdSlice("osapi components", []string{"Written by osapi install."}, nil),
	)
	fails = append(fails, getRow{
		name: "when the read of the owner of osapi.slice fails, it is the error",
		host: host{
			files:     withMap(natsReady, "/etc/systemd/system/osapi.slice", sliceBody),
			modes:     map[string]fs.FileMode{"/etc/systemd/system/osapi.slice": 0o644},
			failAgain: map[string]error{"user.list:": errBoom},
		},
		in: install.GetInput{Components: []install.Part{install.NATS}},
		validateFunc: func(_ install.Result, _ *calls, err error) {
			s.ErrorIs(err, errBoom)
		},
	}, getRow{
		name: "when the map of NATS breaks a rule, the plan is the error",
		host: host{files: withMap(natsReady, install.NATSConfig,
			"nats: {resources: {systemd: {User: root}}}\n")},
		in: install.GetInput{Components: []install.Part{install.NATS}},
		validateFunc: func(_ install.Result, _ *calls, err error) {
			s.ErrorContains(err, "nats.resources.systemd of "+install.NATSConfig)
		},
	}, getRow{
		name: "when the map of the controller breaks a rule, the plan is the error",
		host: host{files: withMap(natsReady, install.ControllerConfig,
			"controller: {resources: {systemd: {CPUWeight: 0}}}\n")},
		in: install.GetInput{Components: []install.Part{install.Controller}},
		validateFunc: func(_ install.Result, _ *calls, err error) {
			s.ErrorContains(err, "controller.resources.systemd of "+install.ControllerConfig)
		},
	}, getRow{
		name: "when the map of the agent breaks a rule, the plan is the error",
		host: host{ping: "0 10", files: map[string]string{
			install.AgentConfig: "agent: {join: \"tls://nats.example.com:4222?token=t\", " +
				"resources: {systemd: {TasksMax: 10%}}}\n",
		}},
		in: install.GetInput{Components: []install.Part{install.Agent}},
		validateFunc: func(_ install.Result, _ *calls, err error) {
			s.ErrorContains(err, "agent.resources.systemd of "+install.AgentConfig)
		},
	}, getRow{
		name: "when the read of the owner of the SELinux module fails, it is the error",
		host: host{
			ping: "0 10", selinux: "loaded",
			files:     map[string]string{install.PolicyFile: "(module)\n"},
			modes:     map[string]fs.FileMode{install.PolicyFile: 0o644},
			failAgain: map[string]error{"user.list:": errBoom},
		},
		policy: func() (string, error) { return "(module)\n", nil },
		in:     install.GetInput{Components: []install.Part{install.Agent}},
		validateFunc: func(_ install.Result, _ *calls, err error) {
			s.ErrorIs(err, errBoom)
		},
	}, getRow{
		name: "when the read of the owner of the AppArmor profile fails, it is the error",
		host: host{
			ping: "0 10", apparmor: "loaded",
			files:     map[string]string{install.ProfileFile: "(module)\n"},
			modes:     map[string]fs.FileMode{install.ProfileFile: 0o644},
			failAgain: map[string]error{"user.list:": errBoom},
		},
		policy: func() (string, error) { return "(module)\n", nil },
		in:     install.GetInput{Components: []install.Part{install.Agent}},
		validateFunc: func(_ install.Result, _ *calls, err error) {
			s.ErrorIs(err, errBoom)
		},
	})
	for _, tc := range []struct {
		what string
		host host
		in   install.GetInput
	}{
		{
			what: "the owner of a copy of the credentials",
			host: host{
				files: map[string]string{
					natsCert: "c", natsCreds: "c", controllerKey: "pub", natsCopy: "cred",
				},
				modes:     map[string]fs.FileMode{natsCopy: 0o640},
				failAgain: map[string]error{"user.list:": errBoom},
			},
			in: install.GetInput{
				Components: []install.Part{install.Controller},
			},
		},
		{
			what: "the owner of the enabled list",
			host: host{
				ping: "0 10",
				files: map[string]string{
					privileged.EnabledPath: string(privileged.FormatEnabled([]string{"sysctl"})),
				},
				modes:     map[string]fs.FileMode{privileged.EnabledPath: 0o644},
				failAgain: map[string]error{"user.list:": errBoom},
			},
			in: install.GetInput{
				Components: []install.Part{install.Agent},
				Privileged: []string{"sysctl"},
			},
		},
		{
			what: "the owner of the config of the agent",
			host: host{
				ping:      "0 10",
				files:     map[string]string{install.AgentConfig: agentYAML},
				failAgain: map[string]error{"user.list:": errBoom},
			},
			in: install.GetInput{Components: []install.Part{install.Agent}},
		},
		{
			what: "the service of the rescue at boot",
			host: host{
				ping: "0 10", fail: map[string]error{"unit.list": errBoom},
			},
			in: install.GetInput{Components: []install.Part{install.Agent}},
		},
		{
			what: "the socket of the broker",
			host: host{
				ping: "0 10", failAgain: map[string]error{"unit.list:": errBoom},
			},
			in: install.GetInput{Components: []install.Part{install.Agent}},
		},
	} {
		fails = append(fails, getRow{
			name: "when the read of " + tc.what + " fails, it is the error",
			host: tc.host,
			in:   tc.in,
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		})
	}
	for _, name := range []string{"user.list", "group.list"} {
		fails = append(fails, getRow{
			name: "when " + name + " fails for the sum of the binary, it is the error",
			host: host{
				ping:      "0 10",
				files:     map[string]string{install.BinarySum: binSum},
				modes:     map[string]fs.FileMode{install.BinarySum: 0o644},
				failAgain: map[string]error{name + ":": errBoom},
			},
			in: install.GetInput{Components: []install.Part{install.NATS}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		})
	}
	planned := memfs.New()
	movePlan, moveApply := migration.Move(migration.File{From: oldKey, To: newKey, Mode: 0o600})
	migrated := []getRow{
		{
			name: "when a migration is pending, the plan has what it would change, and changes " +
				"nothing",
			migrations: []*migration.Migration{
				migration.Define(1, "move-key", "v0.4.0", "Move the key", movePlan, moveApply,
					migration.Stops("osapi-controller")),
			},
			host: host{files: withMap(natsReady, oldKey, "key"), ping: "0 2147483647", fs: planned},
			in:   install.GetInput{Components: all},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.True(r.Changed)
				s.Require().Len(r.Migrations, 1)
				s.Equal(install.Migration{
					Number: 1, Name: "move-key", Module: migration.Module, Doc: "Move the key",
					Stops: []string{"osapi-controller"}, State: "pending",
					Why:     "the install did not run it yet",
					Changes: []string{oldKey + ": move to " + newKey},
				}, r.Migrations[0])
				s.NotContains([]string(*got), "unit.stop:controller")
				_, err = planned.Stat(newKey)
				s.ErrorIs(err, fs.ErrNotExist)
			},
		},
		{
			name: "when the plan of a migration fails, its why is the error",
			migrations: []*migration.Migration{
				migration.Define(1, "move-key", "v0.4.0", "Move the key", movePlan, moveApply),
			},
			host: host{
				files: withMap(withMap(natsReady, oldKey, "key"), newKey, "other"),
				ping:  "0 2147483647",
			},
			in: install.GetInput{Components: all},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Require().Len(r.Migrations, 1)
				s.Contains(r.Migrations[0].Why, "both files are there with a different content")
			},
		},
		{
			name: "when the ledger does not read, the plan is an error",
			migrations: []*migration.Migration{
				migration.Define(1, "move-key", "v0.4.0", "Move the key", movePlan, moveApply),
			},
			host: host{
				files: withMap(natsReady, migration.LedgerFile, "{"), ping: "0 2147483647",
			},
			in: install.GetInput{Components: all},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read the ledger of the migrations")
			},
		},
	}
	for _, tc := range slices.Concat(tests, fails, migrated) {
		s.Run(tc.name, func() {
			if tc.migrations != nil {
				install.SetMigrations(tc.migrations)
			}
			if tc.policy != nil {
				install.SetPolicyText(tc.policy)
			}
			if tc.readFile != nil {
				install.SetReadFile(tc.readFile)
			}
			if tc.executable != nil {
				install.SetExecutable(tc.executable)
			}
			p, got := s.provider(tc.host)
			if tc.compared != nil {
				install.SetCompared(p, tc.compared)
			}
			r, err := behavior.Call(context.Background(), install.Behavior, install.Get, p, tc.in)
			tc.validateFunc(r, got, err)
		})
	}
}

// covers runs the install of in on h, and checks that plan has each step
// that it took.
func (s *LinuxPublicTestSuite) covers(
	h host,
	in install.UpdateInput,
	plan install.Result,
) {
	p, _ := s.provider(h)
	r, err := behavior.Call(context.Background(), install.Behavior, install.Update, p, in)
	s.Require().NoError(err)
	planned := make([]string, 0, len(plan.Steps))
	for _, st := range plan.Steps {
		planned = append(planned, st.Behavior+" "+st.Method+" "+st.Item)
	}
	for _, st := range r.Steps {
		s.Contains(planned, st.Behavior+" "+st.Method+" "+st.Item)
	}
}

func (s *LinuxPublicTestSuite) TestDelete() {
	all := []install.Part{install.NATS, install.Controller, install.Agent}
	// removed is a host whose SELinux module the uninstall removes.
	removed := memfs.New()
	// timer is the call that starts the timer of the uninstall, which runs
	// the step uninstall with stdin.
	timer := func(stdin string) string {
		return "systemd-run:--unit=osapi-uninstall --on-active=5s " +
			"--timer-property=AccuracySec=1s --collect " +
			"--description=osapi uninstall of the agent after its job " +
			"--property=StandardInput=data --property=StandardInputData=" +
			base64.StdEncoding.EncodeToString([]byte(stdin)) +
			// The unit of the uninstall runs in the trust domain.
			" --property=SELinuxContext=system_u:system_r:osapi_step_install_uninstall_t:s0" +
			" --property=AppArmorProfile=-osapi-step-install-uninstall" +
			" " + bin + " agent privileged run install uninstall"
	}
	// units are the units of each component, as a host with each of them
	// has them.
	units := map[string]string{
		"/etc/systemd/system/osapi-nats.service":       "[Unit]\n",
		"/etc/systemd/system/osapi-controller.service": "[Unit]\n",
		"/etc/systemd/system/osapi-agent.service":      "[Unit]\n",
	}
	tests := []deleteRow{
		{
			name: "when the agent runs its own uninstall, a timer of systemd does it later",
			host: host{later: true},
			in:   install.DeleteInput{Components: []install.Part{install.Agent}},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Equal(install.Result{Changed: true, Steps: []install.Step{
					{Behavior: "service", Method: "delete", Item: "agent", Changed: true},
				}}, r)
				s.Equal(calls{timer(`{"components":["agent"]}`)}, *got)
			},
		},
		{
			name: "when the agent purges each component, the timer gets the components and the purge",
			host: host{later: true},
			in:   install.DeleteInput{Components: all, Purge: true},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Equal(calls{
					timer(`{"components":["nats","controller","agent"],"purge":true}`),
				}, *got)
			},
		},
		{
			name: "when each component goes, its units go, and then the slices of osapi",
			in:   install.DeleteInput{Components: all},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(
					got,
					"unit.remove:agent",
					"file.undeploy:/etc/systemd/system/osapi-work.slice",
					"unit.remove:nats",
					"file.undeploy:/etc/systemd/system/osapi.slice",
				)
				s.Less(slices.Index([]string(*got), "unit.remove:nats"),
					slices.Index([]string(*got), "file.undeploy:/etc/systemd/system/osapi.slice"))
			},
		},
		{
			name: "when osapi.slice cannot be removed, it is the error",
			host: host{
				fail: map[string]error{"file.undeploy:/etc/systemd/system/osapi.slice": errBoom},
			},
			in: install.DeleteInput{Components: all},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when only the agent goes, osapi-work.slice goes with it and osapi.slice stays",
			host: host{files: units},
			in:   install.DeleteInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(got, "file.undeploy:/etc/systemd/system/osapi-work.slice")
				s.NotContains(*got, "file.undeploy:/etc/systemd/system/osapi.slice")
			},
		},
		{
			name: "when NATS and the controller go after the agent went, osapi.slice goes too",
			host: host{files: map[string]string{
				"/etc/systemd/system/osapi-nats.service":       "[Unit]\n",
				"/etc/systemd/system/osapi-controller.service": "[Unit]\n",
			}},
			in: install.DeleteInput{Components: []install.Part{install.NATS, install.Controller}},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(got, "unit.remove:nats", "file.undeploy:/etc/systemd/system/osapi.slice")
			},
		},
		{
			name: "when the agent removes only another component, it does it at once",
			host: host{later: true, files: units},
			in:   install.DeleteInput{Components: []install.Part{install.NATS}},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Equal(calls{"unit.remove:nats"}, *got)
			},
		},
		{
			name: "when the timer does not start, it is the error and nothing is removed",
			host: host{later: true, fail: map[string]error{"systemd-run": errBoom}},
			in:   install.DeleteInput{Components: []install.Part{install.Agent}, Purge: true},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "uninstall the agent later")
				s.False(r.Changed)
				s.Len(*got, 1)
			},
		},
		{
			name:       "when the path of the binary that runs does not read, no timer starts",
			host:       host{later: true},
			executable: func() (string, error) { return "", errBoom },
			in:         install.DeleteInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.ErrorIs(err, errBoom)
				s.Empty(*got)
			},
		},
		{
			name: "when it purges each component, it removes the units, the files and the state",
			host: host{changed: map[string]bool{
				"unit.remove": true, "file.undeploy": true, "dir.remove": true,
				"sysctl.delete": true,
			}},
			in: install.DeleteInput{Components: all, Purge: true},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.True(r.Changed)
				s.Equal("unit.remove:agent", (*got)[0])
				s.has(got,
					"sysctl.delete:net.ipv4.ping_group_range",
					"file.undeploy:"+install.AgentConfig, "dir.remove:/var/lib/osapi/agent",
					"file.undeploy:/var/lib/osapi/controller/nats-auth/account.jwt",
					"dir.remove:/var/lib/osapi/controller", "unit.remove:nats",
					"dir.remove:/var/lib/osapi/nats", "file.undeploy:"+install.BinarySum,
					"dir.remove:/var/lib/osapi/privileged", "dir.remove:/etc/osapi/privileged",
				)
				s.Equal("dir.remove:"+install.StateDir, (*got)[len(*got)-1])
			},
		},
		{
			name: "when it does not purge, the configs and the state stay",
			host: host{files: units},
			in:   install.DeleteInput{Components: []install.Part{install.NATS}},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.Equal(calls{"unit.remove:nats"}, *got)
			},
		},
		{
			name: "when the module of SELinux is loaded, it removes it and its file",
			host: host{
				selinux: "loaded", fs: removed,
				files: map[string]string{install.PolicyFile: "(module)\n"},
			},
			in: install.DeleteInput{Components: []install.Part{install.Agent}},
			spansFunc: func(spans []sdktrace.ReadOnlySpan) {
				s.Contains(byName(spans)["file.remove"],
					attribute.String("file.path", install.PolicyFile))
			},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.has(got, "semodule-r:osapi")
				_, serr := removed.Stat(install.PolicyFile)
				s.ErrorIs(serr, fs.ErrNotExist)
				s.Contains(r.Steps, install.Step{
					Behavior: "selinux", Method: "delete", Item: "osapi", Changed: true,
				})
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "delete", Item: install.PolicyFile, Changed: true,
				})
			},
		},
		{
			name: "when the module of SELinux is not loaded and has no file, it removes nothing",
			host: host{selinux: "on"},
			in:   install.DeleteInput{Components: []install.Part{install.Agent}},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.NotContains([]string(*got), "semodule-r:osapi")
				s.Contains(r.Steps, install.Step{
					Behavior: "file", Method: "delete", Item: install.PolicyFile,
				})
			},
		},
		{
			name: "when the file of the module cannot be removed, it is the error",
			host: host{
				selinux: "on",
				files:   map[string]string{install.PolicyFile + "/x": ""},
			},
			in: install.DeleteInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "remove "+install.PolicyFile)
			},
		},
		{
			name: "when the store of SELinux cannot be read, it is an error",
			host: host{selinux: "badstore"},
			in:   install.DeleteInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read /var/lib/selinux/minimum/active/modules")
			},
		},
		{
			name: "when semodule does not remove the module, it is the error",
			host: host{selinux: "loaded", fail: map[string]error{"semodule-r": errBoom}},
			in:   install.DeleteInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "semodule -r osapi: boom")
			},
		},
		{
			name: "when the profile of AppArmor is loaded, it unloads it and removes its file",
			host: host{apparmor: "loaded"},
			in:   install.DeleteInput{Components: []install.Part{install.Agent}},
			validateFunc: func(r install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.before(
					got,
					"apparmor_parser-R:"+install.ProfileFile,
					"file.undeploy:"+install.ProfileFile,
				)
				s.Contains(r.Steps, install.Step{
					Behavior: "apparmor", Method: "delete", Item: "osapi-agent", Changed: true,
				})
			},
		},
		{
			name: "when the profile of AppArmor is not loaded, it removes only its file",
			host: host{apparmor: "on"},
			in:   install.DeleteInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, got *calls, err error) {
				s.Require().NoError(err)
				s.NotContains([]string(*got), "apparmor_parser-R:"+install.ProfileFile)
				s.has(got, "file.undeploy:"+install.ProfileFile)
			},
		},
		{
			name: "when the list of AppArmor profiles cannot be read, the uninstall is an error",
			host: host{apparmor: "badlist"},
			in:   install.DeleteInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "read /sys/kernel/security/apparmor/profiles")
			},
		},
		{
			name: "when apparmor_parser does not unload the profile, it is the error",
			host: host{apparmor: "loaded", fail: map[string]error{"apparmor_parser-R": errBoom}},
			in:   install.DeleteInput{Components: []install.Part{install.Agent}},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorContains(err, "apparmor_parser -R "+install.ProfileFile+": boom")
			},
		},
		{
			name: "when a unit is not there, the uninstall goes on",
			host: host{missing: map[string]bool{"unit:agent": true}},
			in:   install.DeleteInput{Components: []install.Part{install.Agent}},
			validateFunc: func(r install.Result, _ *calls, err error) {
				s.Require().NoError(err)
				s.Contains(r.Steps, install.Step{
					Behavior: "service", Method: "delete", Item: "agent",
				})
			},
		},
	}
	fails := make([]deleteRow, 0, 6)
	for _, name := range []string{"unit.remove", "sysctl.delete", "file.undeploy", "dir.remove"} {
		fails = append(fails, deleteRow{
			name: "when " + name + " fails, it is the error",
			host: host{fail: map[string]error{name: errBoom}},
			in:   install.DeleteInput{Components: all, Purge: true},
			validateFunc: func(_ install.Result, _ *calls, err error) {
				s.ErrorIs(err, errBoom)
			},
		})
	}
	fails = append(fails, deleteRow{
		name: "when the sum of the binary cannot be removed, it is the error",
		host: host{fail: map[string]error{"file.undeploy:" + install.BinarySum: errBoom}},
		in:   install.DeleteInput{Components: all, Purge: true},
		validateFunc: func(_ install.Result, _ *calls, err error) {
			s.ErrorIs(err, errBoom)
		},
	}, deleteRow{
		name: "when the state cannot be removed, it is the error",
		host: host{fail: map[string]error{"dir.remove:" + install.StateDir: errBoom}},
		in:   install.DeleteInput{Components: all, Purge: true},
		validateFunc: func(_ install.Result, _ *calls, err error) {
			s.ErrorIs(err, errBoom)
		},
	}, deleteRow{
		name: "when the credentials cannot be removed, it is the error",
		host: host{fail: map[string]error{
			"file.undeploy:/var/lib/osapi/controller/nats-auth/controller.creds": errBoom,
		}},
		in: install.DeleteInput{
			Components: []install.Part{install.Controller}, Purge: true,
		},
		validateFunc: func(_ install.Result, _ *calls, err error) {
			s.ErrorIs(err, errBoom)
		},
	})

	for _, tc := range append(tests, fails...) {
		s.Run(tc.name, func() {
			if tc.executable != nil {
				install.SetExecutable(tc.executable)
			}
			spans := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			defer otel.SetTracerProvider(previous)
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
			p, got := s.provider(tc.host)
			r, err := behavior.Call(context.Background(), install.Behavior, install.Delete, p,
				tc.in)
			if tc.spansFunc != nil {
				tc.spansFunc(spans.Ended())
			}
			tc.validateFunc(r, got, err)
		})
	}
}

func (s *LinuxPublicTestSuite) TestWait() {
	tests := []struct {
		name    string
		waitFor time.Duration
		cancel  bool
	}{
		{name: "when NATS does not make its files in time, it stops", waitFor: time.Second},
		{name: "when the context ends, it stops", waitFor: time.Hour, cancel: true},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			install.SetWaitFor(tc.waitFor)
			ctx, cancel := context.WithCancel(context.Background())
			if tc.cancel {
				go func() {
					time.Sleep(100 * time.Millisecond)
					cancel()
				}()
			} else {
				defer cancel()
			}
			p, _ := s.provider(host{})
			_, err := behavior.Call(ctx, install.Behavior, install.Update, p,
				install.UpdateInput{Components: []install.Part{install.NATS}, Binary: bin})
			s.ErrorIs(err, install.ErrNATSNotReady)
		})
	}
}

func (s *LinuxPublicTestSuite) TestPartValid() {
	tests := []struct {
		name      string
		component install.Part
		want      bool
	}{
		{
			name:      "when the component is one that osapi installs, it is valid",
			component: install.NATS,
			want:      true,
		},
		{
			name:      "when the component is not one that osapi installs, it is not valid",
			component: install.Part("web"),
			want:      false,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.component.Valid())
		})
	}
}

func (s *LinuxPublicTestSuite) TestValidRemoteFiles() {
	tests := []struct {
		name string
		text string
		want bool
	}{
		{
			name: "when the text has the credentials of the controller and the certificate, it is valid",
			text: `{"controller.creds":"c","nats.crt":"x"}`,
			want: true,
		},
		{
			name: "when the text is not a JSON object, it is not valid",
			text: "creds-of-the-controller",
		},
		{
			name: "when the text has a file that the controller does not take, it is not valid",
			text: `{"controller.creds":"c","other.creds":"x"}`,
		},
		{
			name: "when the text has no credentials of the controller, it is not valid",
			text: `{"nats.crt":"x"}`,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, install.ValidRemoteFiles(tc.text))
		})
	}
}

func (s *LinuxPublicTestSuite) TearDownSubTest() {
	install.ResetHostFacts()
	install.ResetMigrations()
	install.ResetExecutable()
	install.ResetPolicyText()
	install.ResetReadFile()
	install.ResetSpecs()
	install.ResetWaitFor()
}

func (s *LinuxPublicTestSuite) TearDownTest() {
	install.ResetHostFacts()
	install.ResetExecutable()
	install.ResetReadFile()
}

func (s *LinuxPublicTestSuite) TestSums() {
	tests := []struct {
		name         string
		data         string
		validateFunc func(got map[install.Part]string)
	}{
		{
			name: "when the host has an install, it is the sum of each component",
			data: "nats aa\ncontroller bb\nagent cc\n",
			validateFunc: func(got map[install.Part]string) {
				s.Equal(map[install.Part]string{
					install.NATS: "aa", install.Controller: "bb", install.Agent: "cc",
				}, got)
			},
		},
		{
			name: "when the host has no install, it has none",
			validateFunc: func(got map[install.Part]string) {
				s.Empty(got)
				s.NotNil(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(install.Sums([]byte(tc.data)))
		})
	}
}

// failingOn is a file system where each call fn of dir, or of a path under
// dir when dir ends in /, fails.
func failingOn(
	fn avfs.FnVFS,
	dir string,
) avfs.VFS {
	vfs := failfs.New(memfs.New())
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, fp *failfs.FailParam) error {
		if got == fn && (fp.Path == dir || strings.HasSuffix(dir, "/") &&
			strings.HasPrefix(fp.Path, dir)) {
			return errBoom
		}

		return nil
	})

	return vfs
}
