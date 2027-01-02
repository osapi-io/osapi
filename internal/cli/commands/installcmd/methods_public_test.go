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

package installcmd_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/behaviors/install/mocks"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/cli/commands/installcmd"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const bin = "/usr/local/bin/osapi"

var errBoom = errors.New("boom")

type MethodsPublicTestSuite struct {
	suite.Suite
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

// hostOf is the host of a row: what each func of the Deps answers. It is
// no double of an interface: Deps is a struct of funcs.
type hostOf struct {
	euid        int
	binaryErr   error
	providerErr error
	agentConf   bool
	// unsigned is a host whose root allows a development build.
	unsigned bool
	joinErr  error
	// audit writes the entries of the audit log.
	audit func(ctx context.Context, e audit.Entry) error
	// hostnameErr is the error of the read of the hostname.
	hostnameErr error
	// files are the files of the host, by path; nil is a host with only
	// this binary. info is the build information of this binary, and
	// releaseErr the error of the check of a release.
	files      map[string][]byte
	info       *debug.BuildInfo
	releaseErr error
	// readErr is the error of a read of each path that it has.
	readErr map[string]error
	// fs is the file system where the install keeps the entries of the
	// migrations that the audit log did not take.
	fs avfs.VFS
}

// thisBinary is the content of this binary in the tests.
const thisBinary = "osapi binary"

// deps are the Deps of f with the provider p, and the join strings that
// Join gave.
func deps(
	f hostOf,
	p install.Provider,
) installcmd.Deps {
	return installcmd.Deps{
		EUID:   func() int { return f.euid },
		Binary: func() (string, error) { return bin, f.binaryErr },
		Provider: func() (install.Provider, error) {
			if f.providerErr != nil {
				return nil, f.providerErr
			}

			return p, nil
		},
		Exists: func(path string) bool {
			return f.agentConf && path == install.AgentConfig ||
				f.unsigned && path == install.UnsignedSetting
		},
		Join: func(context.Context) (string, error) {
			return "nats://hub:4222?token=t", f.joinErr
		},
		UI:       func() string { return "https://hub:8080" },
		Hostname: func() (string, error) { return "hub", f.hostnameErr },
		Audit:    f.audit,
		ReadFile: func(path string) ([]byte, error) {
			if err := f.readErr[path]; err != nil {
				return nil, err
			}
			files := f.files
			if files == nil {
				files = map[string][]byte{bin: []byte(thisBinary)}
			}
			if data, ok := files[path]; ok {
				return data, nil
			}

			return nil, fs.ErrNotExist
		},
		BuildInfo: func(io.ReaderAt) (*debug.BuildInfo, error) {
			if f.info == nil {
				return nil, errors.New("no build information")
			}

			return f.info, nil
		},
		Release: func(context.Context, []byte) error { return f.releaseErr },
		FS:      f.fs,
	}
}

// step is a step of a result.
func step(
	item string,
) install.Step {
	return install.Step{Behavior: "service", Method: "start", Item: item, Changed: true}
}

func (s *MethodsPublicTestSuite) TestInstall() {
	servers := install.UpdateInput{
		Components: []install.Part{install.NATS, install.Controller}, Binary: bin,
	}
	// A host that has the agent of another binary, and the controller key
	// that admitted it: an upgrade needs a signature of the fleet that this
	// key endorsed, or a release.
	sum := sha256.Sum256([]byte(thisBinary))
	thisSum := hex.EncodeToString(sum[:])
	controller, err := buildkey.Load(context.Background(), memfs.New(), "/controller")
	s.Require().NoError(err)
	build, err := buildkey.Load(context.Background(), memfs.New(), "/build")
	s.Require().NoError(err)
	signed, err := buildkey.Sign(context.Background(), types.BuildSignature{
		Key: 2, SHA256: thisSum, SignedBy: "alice", SignedAt: time.Now().UTC(),
		Extensions: []types.BuildModule{},
	}, build.Sign)
	s.Require().NoError(err)
	sig, err := buildkey.Endorse(context.Background(), signed,
		types.BuildKey{Number: 2, PublicKey: build.PublicKey()}, controller.Sign)
	s.Require().NoError(err)
	signature, err := json.Marshal(sig)
	s.Require().NoError(err)
	// upgrade is the files of a host with an install of another binary, with
	// more.
	upgrade := func(more map[string][]byte) map[string][]byte {
		files := map[string][]byte{
			bin:               []byte(thisBinary),
			install.BinarySum: []byte("agent " + strings.Repeat("0", 64) + "\n"),
			"/var/lib/osapi/agent/pki/enrolled-controller.pub": pki.PublicKeyPEM(
				controller.PublicKey(),
			),
		}
		maps.Copy(files, more)

		return files
	}
	// agentOnly installs the agent of a host that has its config.
	agentOnly := func(p *mocks.MockProvider) {
		p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(install.Result{}, nil)
	}
	other := sig
	other.SHA256 = strings.Repeat("1", 64)
	otherSignature, err := json.Marshal(other)
	s.Require().NoError(err)
	// remote is the input of a controller with NATS on another host, and copied
	// what its install gives.
	remote := installcmd.InstallInput{
		Controller: true, URL: "https://ops.example.com", NATSURL: "tls://192.0.2.10:4222",
		NATSAuth: `{"controller.creds":"creds-of-the-controller"}`,
	}
	copied := install.Result{Changed: true, Steps: []install.Step{
		step("controller"),
		{
			Behavior: "file", Method: "update", Changed: true, Fingerprint: "0123456789abcdef",
			Item: "/var/lib/osapi/controller/nats-auth/controller.creds",
		},
		{
			Behavior: "file", Method: "update", Changed: true, Fingerprint: "fedcba9876543210",
			Item: "/var/lib/osapi/controller/pki/nats-ca.pem",
		},
		{
			Behavior: "file", Method: "update", Fingerprint: "0000000000000000",
			Item: "/var/lib/osapi/controller/nats-auth/account.pub",
		},
	}}
	var entry audit.Entry
	// ranKey is a migration that the install ran.
	ranKey := install.Migration{
		Number:  1,
		Name:    "move-key",
		Module:  "github.com/osapi-io/osapi",
		State:   "ran",
		Build:   "v0.4.0",
		Changes: []string{"/var/lib/osapi/old/key: move to /var/lib/osapi/new/key"},
	}
	// keeps is a host whose audit log does not take an entry, and sends one
	// with a kept entry.
	keeps, sends := memfs.New(), memfs.New()
	for _, h := range []avfs.VFS{keeps, sends} {
		s.Require().NoError(h.MkdirAll("/var/lib/osapi", 0o755))
	}
	keptEntry, err := json.Marshal([]audit.Entry{{Action: "install.migrate", Target: "kept-key"}})
	s.Require().NoError(err)
	s.Require().NoError(avfs.WriteFile(sends, "/var/lib/osapi/install.audit", keptEntry, 0o600))
	// unread is a host whose kept entries do not parse, and nodir a host
	// with no directory for them.
	unread, nodir := memfs.New(), memfs.New()
	// allows and removes are hosts that get and lose the setting of a
	// development build.
	allows, removes := memfs.New(), memfs.New()
	for _, h := range []avfs.VFS{allows, removes} {
		s.Require().NoError(h.MkdirAll("/etc/osapi/privileged", 0o755))
	}
	s.Require().NoError(avfs.WriteFile(removes, install.UnsignedSetting, nil, 0o644))
	s.Require().NoError(unread.MkdirAll("/var/lib/osapi", 0o755))
	s.Require().NoError(avfs.WriteFile(unread, "/var/lib/osapi/install.audit", []byte("{"), 0o600))
	tests := []struct {
		name  string
		host  hostOf
		in    installcmd.InstallInput
		setup func(p *mocks.MockProvider)
		// copies is whether the audit log gets the copy of the files of NATS.
		copies bool
		// limits is whether the audit log gets the limits that the install
		// read back.
		limits bool
		// unsigned is whether the audit log gets the change of the setting of a
		// development build.
		unsigned bool
		// migrate is how many entries install.migrate the audit log gets,
		// and migrateErr what it answers.
		migrate      int
		migrateErr   error
		validateFunc func(installcmd.InstallOutput, error)
	}{
		{
			name: "when the install runs a migration, the output has it and the audit entry " +
				"install.migrate names it",
			in: installcmd.InstallInput{Agent: true},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(install.Result{
					Changed: true, Steps: []install.Step{step("agent")},
					Migrations: []install.Migration{ranKey},
				}, nil)
			},
			migrate: 1,
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]install.Migration{ranKey}, out.Migrations)
				s.Equal("install.migrate", entry.Action)
				s.Equal("move-key", entry.Target)
				s.Equal(200, entry.ResponseCode)
				s.Equal("number=1 module=github.com/osapi-io/osapi build=v0.4.0 changes=1",
					entry.RequestSummary)
			},
		},
		{
			name: "when a migration fails, the audit entry has the code 500 and the error",
			in:   installcmd.InstallInput{Agent: true},
			setup: func(p *mocks.MockProvider) {
				failed := ranKey
				failed.State, failed.Why, failed.Changes = "failed", "no disk", nil
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(install.Result{
					Migrations: []install.Migration{failed},
				}, errors.New("the migration 0001 move-key: no disk"))
			},
			migrate: 1,
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorContains(err, "no disk")
				s.Equal(500, entry.ResponseCode)
				s.Contains(entry.RequestSummary, "error=no disk")
			},
		},
		{
			name: "when the audit log does not take the entry of a migration, the install keeps it",
			in:   installcmd.InstallInput{Agent: true},
			host: hostOf{fs: keeps},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(install.Result{
					Migrations: []install.Migration{ranKey},
				}, nil)
			},
			migrate:    1,
			migrateErr: errors.New("NATS could not be reached"),
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				b, err := avfs.ReadFile(keeps, "/var/lib/osapi/install.audit")
				s.Require().NoError(err)
				var kept []audit.Entry
				s.Require().NoError(json.Unmarshal(b, &kept))
				s.Require().Len(kept, 1)
				s.Equal("move-key", kept[0].Target)
				info, err := keeps.Stat("/var/lib/osapi/install.audit")
				s.Require().NoError(err)
				s.Equal(fs.FileMode(0o600), info.Mode().Perm())
			},
		},
		{
			name: "when the install has kept entries, the next install sends them and removes the file",
			in:   installcmd.InstallInput{Agent: true},
			host: hostOf{fs: sends},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(install.Result{}, nil)
			},
			migrate: 1,
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.Equal("kept-key", entry.Target)
				_, err = sends.Stat("/var/lib/osapi/install.audit")
				s.ErrorIs(err, fs.ErrNotExist)
			},
		},
		{
			name: "when the kept entries do not parse, the install sends only the entry of its migration",
			in:   installcmd.InstallInput{Agent: true},
			host: hostOf{fs: unread},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(install.Result{
					Migrations: []install.Migration{ranKey},
				}, nil)
			},
			migrate: 1,
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.Equal("move-key", entry.Target)
			},
		},
		{
			name: "when the install cannot keep the entry of a migration, it still installs",
			in:   installcmd.InstallInput{Agent: true},
			host: hostOf{fs: nodir},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(install.Result{
					Migrations: []install.Migration{ranKey},
				}, nil)
			},
			migrate:    1,
			migrateErr: errors.New("NATS could not be reached"),
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				_, err = nodir.Stat("/var/lib/osapi/install.audit")
				s.ErrorIs(err, fs.ErrNotExist)
			},
		},
		{
			name: "when the install has no file system, it keeps no entry",
			in:   installcmd.InstallInput{Agent: true},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(install.Result{
					Migrations: []install.Migration{ranKey},
				}, nil)
			},
			migrate:    1,
			migrateErr: errors.New("NATS could not be reached"),
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the install reads limits back, the output has them and the audit entry names each",
			in:   installcmd.InstallInput{Agent: true},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(install.Result{
					Changed: true, Steps: []install.Step{step("agent")},
					Limits: []install.Limit{
						{
							Unit:      "osapi-agent.service",
							Directive: "MemoryHigh",
							Set:       "1G",
							Read:      "1073741824",
						},
						{
							Unit:      "osapi-work.slice",
							Directive: "IOWeight",
							Set:       "200",
							Read:      "200",
							Differs:   "the host has no io controller",
						},
					},
				}, nil)
			},
			limits: true,
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.Len(out.Limits, 2)
				s.Equal("install.limits", entry.Action)
				s.Equal("osapi-agent.service,osapi-work.slice", entry.Target)
				s.Contains(
					entry.RequestSummary,
					"osapi-agent.service MemoryHigh=1G read=1073741824; "+
						"osapi-work.slice IOWeight=200 read=200 differs=the host has no io controller",
				)
			},
		},
		{
			name: "when the host is new, it installs the servers, then the agent with a join token",
			in:   installcmd.InstallInput{Privileged: []string{"sysctl"}},
			setup: func(p *mocks.MockProvider) {
				gomock.InOrder(
					p.EXPECT().Install(gomock.Any(), servers).Return(install.Result{
						Changed: true, Steps: []install.Step{step("nats")},
					}, nil),
					p.EXPECT().Install(gomock.Any(), gomock.Any()).
						DoAndReturn(func(_ context.Context, in install.UpdateInput) (install.Result, error) {
							s.Equal([]install.Part{install.Agent}, in.Components)
							s.Equal("nats://hub:4222?token=t", in.Join.Reveal())
							s.Equal([]string{"sysctl"}, in.Privileged)

							return install.Result{
								Changed: true, Steps: []install.Step{step("agent")},
								Restarted: []string{"osapi-agent"},
							}, nil
						}),
				)
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.True(out.Changed)
				s.Equal([]install.Step{step("nats"), step("agent")}, out.Steps)
				s.Equal([]string{"osapi-agent"}, out.Restarted)
				s.Equal("https://hub:8080", out.UI)
				s.Contains(out.Next, "controller token generate")
			},
		},
		{
			name: "when the host has another binary, and the signature of the fleet is beside " +
				"this one, it installs it",
			host: hostOf{
				agentConf: true, files: upgrade(map[string][]byte{bin + ".sig": signature}),
				releaseErr: errBoom,
			},
			in:    installcmd.InstallInput{Agent: true},
			setup: agentOnly,
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name:  "when the host has another binary, and this one is a release, it installs it",
			host:  hostOf{agentConf: true, files: upgrade(nil)},
			in:    installcmd.InstallInput{Agent: true},
			setup: agentOnly,
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the host has another binary, and this one has no signature and is not a " +
				"release, it installs nothing, and says why",
			host: hostOf{agentConf: true, files: upgrade(nil), releaseErr: errBoom},
			in:   installcmd.InstallInput{Agent: true},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, installcmd.ErrUnsigned)
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "no signature: ")
			},
		},
		{
			name: "when the host has another binary, and allows a development build, it " +
				"installs it, and root allows one for the step install",
			host: hostOf{
				agentConf: true, files: upgrade(nil), releaseErr: errBoom, fs: allows,
			},
			in:       installcmd.InstallInput{Agent: true, AllowUnsigned: true},
			setup:    agentOnly,
			unsigned: true,
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				_, err = allows.Stat(install.UnsignedSetting)
				s.Require().NoError(err)
				s.Equal(install.UnsignedSetting, entry.Target)
				s.Equal("allowed", entry.RequestSummary)
			},
		},
		{
			name: "when a host that allows a development build installs with no " +
				"--allow-unsigned, root removes the setting",
			host:     hostOf{agentConf: true, unsigned: true, fs: removes},
			in:       installcmd.InstallInput{Agent: true},
			setup:    agentOnly,
			unsigned: true,
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				_, err = removes.Stat(install.UnsignedSetting)
				s.ErrorIs(err, fs.ErrNotExist)
				s.Equal("removed", entry.RequestSummary)
			},
		},
		{
			name:  "when the setting of a development build cannot be written, it is the error",
			host:  hostOf{agentConf: true, fs: memfs.New()},
			in:    installcmd.InstallInput{Agent: true, AllowUnsigned: true},
			setup: agentOnly,
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorContains(err, "change "+install.UnsignedSetting)
			},
		},
		{
			name: "when the signature beside this binary is not JSON, it installs nothing",
			host: hostOf{
				agentConf: true, files: upgrade(map[string][]byte{bin + ".sig": []byte("{")}),
				releaseErr: errBoom,
			},
			in: installcmd.InstallInput{Agent: true},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, installcmd.ErrUnsigned)
				s.ErrorContains(err, bin+".sig is not a signature: ")
			},
		},
		{
			name: "when no controller key of the host endorsed the build key, it installs nothing",
			host: hostOf{
				agentConf: true, releaseErr: errBoom,
				files: upgrade(map[string][]byte{
					bin + ".sig": signature,
					"/var/lib/osapi/agent/pki/enrolled-controller.pub": pki.PublicKeyPEM(
						build.PublicKey(),
					),
					"/var/lib/osapi/controller/pki/controller.pub": []byte("not a key"),
				}),
			},
			in: installcmd.InstallInput{Agent: true},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, installcmd.ErrUnsigned)
				s.ErrorContains(err, "no controller key of this host endorsed build key 2")
			},
		},
		{
			name: "when the key of the controller of the host, which its signer keeps, endorsed " +
				"it, it installs it",
			host: hostOf{
				agentConf: true, releaseErr: errBoom,
				files: upgrade(map[string][]byte{
					bin + ".sig": signature,
					"/var/lib/osapi/agent/pki/enrolled-controller.pub": nil,
					"/var/lib/osapi/signer/controller.pub": pki.PublicKeyPEM(
						controller.PublicKey(),
					),
				}),
			},
			in:    installcmd.InstallInput{Agent: true},
			setup: agentOnly,
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the signature is of another binary, it installs nothing",
			host: hostOf{
				agentConf: true, releaseErr: errBoom,
				files: upgrade(map[string][]byte{bin + ".sig": otherSignature}),
			},
			in: installcmd.InstallInput{Agent: true},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, installcmd.ErrUnsigned)
				s.ErrorContains(err, "the signature is of the SHA-256 "+other.SHA256)
			},
		},
		{
			name: "when the host has an install of this binary, it needs no signature",
			host: hostOf{
				agentConf: true, releaseErr: errBoom,
				files: upgrade(map[string][]byte{
					install.BinarySum: []byte("agent " + thisSum + "\n"),
				}),
			},
			in:    installcmd.InstallInput{Agent: true},
			setup: agentOnly,
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the host has another binary of a component that this run does not " +
				"install, it needs no signature",
			host: hostOf{
				agentConf: true, releaseErr: errBoom,
				files: upgrade(map[string][]byte{
					install.BinarySum: []byte("nats " + strings.Repeat("0", 64) + "\n"),
				}),
			},
			in:    installcmd.InstallInput{Agent: true},
			setup: agentOnly,
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the sums of the install of the host do not read, it installs nothing",
			host: hostOf{
				agentConf: true,
				files:     upgrade(nil),
				readErr:   map[string]error{install.BinarySum: fs.ErrPermission},
			},
			in: installcmd.InstallInput{Agent: true},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, fs.ErrPermission)
				s.ErrorContains(err, "read "+install.BinarySum+": ")
			},
		},
		{
			name: "when this binary does not read, it installs nothing",
			host: hostOf{files: map[string][]byte{}},
			in:   installcmd.InstallInput{URL: "https://ops.example.com"},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, fs.ErrNotExist)
				s.ErrorContains(err, "read this binary: ")
			},
		},
		{
			name: "when the host is new and has a tracing endpoint, NATS, the controller and the agent get it",
			in: installcmd.InstallInput{
				Tracing: "hub.example.com:4317", TracingTLS: true,
				TracingServerName: "hub.example.com", TracingCAFile: "/etc/ssl/ca.pem",
			},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Times(2).
					DoAndReturn(func(_ context.Context, in install.UpdateInput) (install.Result, error) {
						s.Equal("hub.example.com:4317", in.Tracing)
						s.True(in.TracingTLS)
						s.Equal("hub.example.com", in.TracingServerName)
						s.Equal("/etc/ssl/ca.pem", in.TracingCAFile)

						return install.Result{}, nil
					})
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the units load TLS files as credentials, NATS and the controller get them",
			host: hostOf{joinErr: errBoom},
			in: installcmd.InstallInput{
				NATS: true, NATSURL: "tls://192.0.2.10:4222", TLSCredentials: []string{"nats"},
			},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), install.UpdateInput{
					Components: []install.Part{install.NATS}, Binary: bin,
					NATSURL: "tls://192.0.2.10:4222", Credentials: []string{"nats"},
				}).Return(install.Result{}, nil)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when only NATS installs, it has the URL of NATS, and no agent joins",
			host: hostOf{joinErr: errBoom},
			in:   installcmd.InstallInput{NATS: true, NATSURL: "tls://192.0.2.10:4222"},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), install.UpdateInput{
					Components: []install.Part{install.NATS}, Binary: bin,
					NATSURL: "tls://192.0.2.10:4222",
				}).Return(install.Result{Changed: true, Steps: []install.Step{step("nats")}}, nil)
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]install.Step{step("nats")}, out.Steps)
				s.Empty(out.UI)
				s.Empty(out.Next)
			},
		},
		{
			name: "when NATS is on another host, the controller gets its files, the audit log the " +
				"fingerprints of the new ones, and the agent joins",
			in:     remote,
			copies: true,
			setup: func(p *mocks.MockProvider) {
				gomock.InOrder(
					p.EXPECT().Install(gomock.Any(), install.UpdateInput{
						Components: []install.Part{install.Controller}, Binary: bin,
						URL: remote.URL, NATSURL: remote.NATSURL, NATSAuth: remote.NATSAuth,
					}).Return(copied, nil),
					p.EXPECT().Install(gomock.Any(), install.UpdateInput{
						Components: []install.Part{install.Agent}, Binary: bin,
						Join: "nats://hub:4222?token=t",
					}).Return(install.Result{}, nil),
				)
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.Equal("https://hub:8080", out.UI)
				got := fmt.Sprintf("%+v", entry)
				s.Contains(got, "tls://192.0.2.10:4222")
				s.Contains(got, "controller.creds=0123456789abcdef nats-ca.pem=fedcba9876543210")
				s.NotContains(got, "account.pub")
				s.NotContains(got, "creds-of-the-controller")
			},
		},
		{
			name:   "when the install of the controller fails after the copy, the audit log has the copy",
			in:     remote,
			copies: true,
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(copied, errBoom)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when no file of NATS changed, the audit log has no entry",
			in:   remote,
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Times(2).
					Return(install.Result{Steps: copied.Steps[3:]}, nil)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when it is a dry run of the controller, it reads the copies of the files of NATS",
			in: installcmd.InstallInput{
				Controller: true, DryRun: true, URL: remote.URL, NATSURL: remote.NATSURL,
				NATSAuth: remote.NATSAuth,
			},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Plan(gomock.Any(), install.GetInput{
					Components: []install.Part{install.Controller, install.Agent},
					URL:        remote.URL, NATSAuth: remote.NATSAuth,
				}).Return(copied, nil)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the host has the config of the agent, it makes no join token",
			host: hostOf{agentConf: true, joinErr: errBoom},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), servers).Return(install.Result{}, nil)
				p.EXPECT().Install(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, in install.UpdateInput) (install.Result, error) {
						s.True(in.Join.IsZero())

						return install.Result{}, nil
					})
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.False(out.Changed)
				s.Equal([]string{}, out.Restarted)
			},
		},
		{
			name: "when only the agent installs, it has the join string, the labels and the tracing of the input",
			in: installcmd.InstallInput{
				Agent: true, Join: "nats://other:4222", Labels: map[string]string{"group": "web"},
				Tracing: "collector.example.com:4317", TracingTLS: true,
				TracingServerName: "collector.example.com", TracingCAFile: "/etc/ssl/ca.pem",
				Restart: true,
			},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, in install.UpdateInput) (install.Result, error) {
						s.Equal([]install.Part{install.Agent}, in.Components)
						s.Equal("nats://other:4222", in.Join.Reveal())
						s.Equal(map[string]string{"group": "web"}, in.Labels)
						s.Equal("collector.example.com:4317", in.Tracing)
						s.True(in.TracingTLS)
						s.Equal("collector.example.com", in.TracingServerName)
						s.Equal("/etc/ssl/ca.pem", in.TracingCAFile)
						s.True(in.Restart)

						return install.Result{Changed: true}, nil
					})
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.True(out.Changed)
				s.Empty(out.UI)
			},
		},
		{
			name: "when it is a dry run with TLS credentials, the plan has them",
			in:   installcmd.InstallInput{DryRun: true, TLSCredentials: []string{"api", "nats"}},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Plan(gomock.Any(), install.GetInput{
					Components: []install.Part{
						install.NATS, install.Controller, install.Agent,
					},
					Credentials: []string{"api", "nats"},
				}).Return(install.Result{Changed: true, Steps: []install.Step{step("nats")}}, nil)
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.True(out.Changed)
			},
		},
		{
			name: "when it is a dry run, it reads each step and changes nothing",
			in:   installcmd.InstallInput{DryRun: true},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Plan(gomock.Any(), install.GetInput{
					Components: []install.Part{
						install.NATS, install.Controller, install.Agent,
					},
				}).Return(install.Result{Changed: true, Steps: []install.Step{step("nats")}}, nil)
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.True(out.Changed)
				s.Len(out.Steps, 1)
			},
		},
		{
			name: "when it is a dry run of the agent, it reads only the agent, with its list and restart",
			in: installcmd.InstallInput{
				Agent: true, DryRun: true, Privileged: []string{"sysctl"}, Restart: true,
			},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Plan(gomock.Any(), install.GetInput{
					Components: []install.Part{install.Agent},
					Privileged: []string{"sysctl"}, Restart: true,
				}).Return(install.Result{}, nil)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the servers fail, it is the error, and the agent does not install",
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), servers).Return(install.Result{
					Steps: []install.Step{step("nats")},
				}, errBoom)
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.ErrorIs(err, errBoom)
				s.Len(out.Steps, 1)
			},
		},
		{
			name: "when the join token cannot be made, it is the error",
			host: hostOf{joinErr: errBoom},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), servers).Return(install.Result{}, nil)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "make the join token of the agent")
			},
		},
		{
			name: "when the agent fails, it is the error",
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), servers).Return(install.Result{}, nil)
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(install.Result{}, errBoom)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the user is not root, it is refused",
			host: hostOf{euid: 1000},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, installcmd.ErrNotRoot)
			},
		},
		{
			name: "when the platform has no install, it is refused",
			host: hostOf{providerErr: behavior.ErrUnsupported},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
		{
			name: "when the binary cannot be found, it is an error",
			host: hostOf{binaryErr: errBoom},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "find this binary")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			p := mocks.NewMockProvider(ctrl)
			if tc.setup != nil {
				tc.setup(p)
			}
			// A write that no row expects fails it.
			w := auditmocks.NewMockWriter(ctrl)
			if tc.copies {
				w.EXPECT().Write(gomock.Any(), audittest.Action("natsauth.copy")).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						entry = e

						return nil
					})
			}
			if tc.migrate > 0 {
				w.EXPECT().Write(gomock.Any(), audittest.Action("install.migrate")).
					Times(tc.migrate).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						entry = e

						return tc.migrateErr
					})
			}
			if tc.unsigned {
				w.EXPECT().Write(gomock.Any(), audittest.Action("install.unsigned")).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						entry = e

						return nil
					})
			}
			if tc.limits {
				w.EXPECT().Write(gomock.Any(), audittest.Action("install.limits")).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						entry = e

						return nil
					})
			}
			tc.host.audit = w.Write
			out, err := installcmd.Install(context.Background(), deps(tc.host, p), tc.in)
			tc.validateFunc(out, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestUninstall() {
	tests := []struct {
		name string
		host hostOf
		in   installcmd.UninstallInput
		// audits is the number of the entries that the uninstall writes: its
		// entry before the change, and the entry of a failure after it.
		audits int
		// setup gives the call of the uninstall, which comes after the entry.
		setup        func(p *mocks.MockProvider) *gomock.Call
		validateFunc func(out installcmd.UninstallOutput, entries []audit.Entry, err error)
	}{
		{
			name:   "when it purges, it writes its entry, then removes each component with its state",
			in:     installcmd.UninstallInput{Purge: true},
			audits: 1,
			setup: func(p *mocks.MockProvider) *gomock.Call {
				return p.EXPECT().Uninstall(gomock.Any(), install.DeleteInput{
					Components: []install.Part{
						install.NATS, install.Controller, install.Agent,
					},
					Purge: true,
				}).Return(install.Result{Changed: true, Steps: []install.Step{step("agent")}}, nil)
			},
			validateFunc: func(out installcmd.UninstallOutput, entries []audit.Entry, err error) {
				s.Require().NoError(err)
				s.True(out.Changed)
				s.Len(out.Steps, 1)
				s.Require().Len(entries, 1)
				s.Equal(audit.ActorLocal, entries[0].Actor)
				s.Equal("hub", entries[0].Target)
				s.Equal("purge=true", entries[0].RequestSummary)
				s.Equal(http.StatusOK, entries[0].ResponseCode)
			},
		},
		{
			name:   "when the uninstall fails, it is the error, and a second entry has the failure",
			audits: 2,
			setup: func(p *mocks.MockProvider) *gomock.Call {
				return p.EXPECT().
					Uninstall(gomock.Any(), gomock.Any()).
					Return(install.Result{}, errBoom)
			},
			validateFunc: func(_ installcmd.UninstallOutput, entries []audit.Entry, err error) {
				s.ErrorIs(err, errBoom)
				s.Require().Len(entries, 2)
				s.Equal("purge=false", entries[0].RequestSummary)
				s.Equal(http.StatusOK, entries[0].ResponseCode)
				s.Equal("purge=false error="+errBoom.Error(), entries[1].RequestSummary)
				s.Equal(http.StatusInternalServerError, entries[1].ResponseCode)
			},
		},
		{
			name: "when the hostname does not read, it is the error, and nothing is removed",
			host: hostOf{hostnameErr: errBoom},
			validateFunc: func(_ installcmd.UninstallOutput, _ []audit.Entry, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "read the hostname")
			},
		},
		{
			name: "when the user is not root, it is refused",
			host: hostOf{euid: 1000},
			validateFunc: func(_ installcmd.UninstallOutput, _ []audit.Entry, err error) {
				s.ErrorIs(err, installcmd.ErrNotRoot)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			p := mocks.NewMockProvider(ctrl)
			// The entry comes before the uninstall stops a unit, and the entry of
			// a failure after it.
			var entries []audit.Entry
			w := auditmocks.NewMockWriter(ctrl)
			keep := func(_ context.Context, e audit.Entry) error {
				entries = append(entries, e)

				return nil
			}
			if tc.audits > 0 {
				written := w.EXPECT().Write(gomock.Any(), audittest.Action("osapi.uninstall")).
					DoAndReturn(keep)
				call := tc.setup(p).After(written)
				if tc.audits > 1 {
					w.EXPECT().Write(gomock.Any(), audittest.Action("osapi.uninstall")).
						DoAndReturn(keep).After(call)
				}
			}
			tc.host.audit = w.Write
			out, err := installcmd.Uninstall(context.Background(), deps(tc.host, p), tc.in)
			tc.validateFunc(out, entries, err)
		})
	}
}
