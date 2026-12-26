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

package pkikey_test

import (
	"context"
	"errors"
	iofs "io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/bus/storekey"
	"github.com/osapi-io/osapi/internal/cli/commands/pkikey"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault/mocks"
)

type MethodsPublicTestSuite struct {
	suite.Suite
	fs     avfs.VFS
	kv     *mocks.MockKV
	audits []audit.Entry
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.fs = memfs.New()
	s.kv = mocks.NewMockKV(gomock.NewController(s.T()))
	s.audits = nil
}

// jetStreamKey writes the key of the JetStream store, as NATS makes it at
// its first start.
func (s *MethodsPublicTestSuite) jetStreamKey() {
	s.Require().NoError(s.fs.MkdirAll("/nats", 0o750))
	s.Require().
		NoError(s.fs.WriteFile("/nats/js.key", []byte(strings.Repeat("ab", 32)+"\n"), 0o640))
}

// deps is a host with each kind of key in the config: the controller's
// and the agent's in their key directories, a JetStream key file, a vault
// with a key file, one with a key in a variable, one with neither, and a
// vault of another type, which has no key of osapi.
func (s *MethodsPublicTestSuite) deps() pkikey.Deps {
	// A create writes key.create and a rotation key.rotate, and nothing else
	// writes an entry.
	w := auditmocks.NewMockWriter(gomock.NewController(s.T()))
	capture := func(_ context.Context, e audit.Entry) error {
		s.audits = append(s.audits, e)

		return nil
	}
	w.EXPECT().Write(gomock.Any(), audittest.Action("key.create")).DoAndReturn(capture).AnyTimes()
	w.EXPECT().Write(gomock.Any(), audittest.Action("key.rotate")).DoAndReturn(capture).AnyTimes()
	var c config.Config
	c.Controller.PKI.KeyDir = "/ctl"
	c.Agent.PKI.KeyDir = "/agt"
	c.NATS.Server.JetStream.KeyFile = "/nats/js.key"
	c.NATS.Server.StoreDir = "/var/lib/osapi/nats"
	c.NATS.Secrets.Bucket = "secrets"
	c.Controller.Secrets.Vaults = []vault.Spec{
		{Name: "default", Type: natsvault.TypeName, KeyFile: "/v/default.key"},
		{Name: "env", Type: natsvault.TypeName, KeyEnv: "VAULT_KEY"},
		{Name: "none", Type: natsvault.TypeName},
		{Name: "other", Type: "aws"},
	}

	return pkikey.Deps{
		FS:     s.fs,
		Config: c,
		Identity: func() (*identity.Identity, error) {
			return &identity.Identity{MachineID: "m-1", Hostname: "web-01"}, nil
		},
		Dial: func(context.Context) (natsvault.KV, func(), error) { return s.kv, func() {}, nil },
		LookupEnv: func(k string) (string, bool) {
			if k == "VAULT_KEY" {
				return strings.Repeat("ab", 32), true
			}

			return "", false
		},
		Audit: w.Write,
	}
}

// failing is fs, where the call fn fails.
func failing(
	fs avfs.VFS,
	fn avfs.FnVFS,
) avfs.VFS {
	vfs := failfs.New(fs)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, _ *failfs.FailParam) error {
		if got == fn {
			return errors.New("injected")
		}

		return nil
	})

	return vfs
}

// denied is fs, where a read of each of paths fails as a file that this
// user cannot read does.
func denied(
	fs avfs.VFS,
	paths ...string,
) avfs.VFS {
	vfs := failfs.New(fs)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, fp *failfs.FailParam) error {
		if (got == avfs.FnReadFile || got == avfs.FnOpenFile) && slices.Contains(paths, fp.Path) {
			return &iofs.PathError{Op: "open", Path: fp.Path, Err: iofs.ErrPermission}
		}

		return nil
	})

	return vfs
}

// byName is the keys of list by name.
func byName(
	keys []pkikey.Key,
) map[string]pkikey.Key {
	out := map[string]pkikey.Key{}
	for _, k := range keys {
		out[k.Name] = k
	}

	return out
}

func (s *MethodsPublicTestSuite) TestList() {
	s.Run("a host where nothing has started has no key but the one in a variable", func() {
		got, err := pkikey.List(context.Background(), s.deps(), pkikey.ListInput{})
		s.Require().NoError(err)
		keys := byName(got.Items)
		s.Len(keys, 7)
		for _, n := range []string{"controller", "agent", "agent-encryption", "jetstream", "vault:default", "vault:none"} {
			s.Equal(pkikey.StateNotMade, keys[n].State)
		}
		s.Equal(pkikey.StateOK, keys["vault:env"].State)
		s.Equal("$VAULT_KEY", keys["vault:env"].File)
		s.Len(keys["vault:env"].KeyID, 16)
	})

	s.Run("each key that osapi made, with its fingerprint or its ID, never the key", func() {
		d := s.deps()
		s.jetStreamKey()
		for _, n := range []string{"controller", "agent", "vault:default"} {
			_, err := pkikey.Create(context.Background(), d, pkikey.CreateInput{Name: n})
			s.Require().NoError(err)
		}
		got, err := pkikey.List(context.Background(), d, pkikey.ListInput{})
		s.Require().NoError(err)
		keys := byName(got.Items)
		ctl := pki.New(s.fs, "/ctl", "controller")
		s.Require().NoError(ctl.LoadOrGenerate(context.Background()))
		s.Equal(ctl.Fingerprint(), keys["controller"].Fingerprint)
		s.Equal("/ctl/controller.skey", keys["controller"].File)
		agt := pki.New(s.fs, "/agt", "agent", pki.WithEncryptionKey())
		s.Require().NoError(agt.LoadOrGenerate(context.Background()))
		s.Equal(
			agt.Fingerprint(),
			keys["agent"].Fingerprint,
		)
		s.Equal(agt.EncryptionPublicKey(), keys["agent-encryption"].PublicKey)
		s.Len(keys["jetstream"].KeyID, 16)
		s.Equal("AES-256-GCM", keys["jetstream"].Algorithm)
		for _, k := range keys {
			s.True(k.Approved)
		}
		s.Equal(1, keys["vault:default"].Keys)
		data, err := s.fs.ReadFile("/nats/js.key")
		s.Require().NoError(err)
		s.NotContains(keys["jetstream"].KeyID, strings.TrimSpace(string(data))[:16])
	})

	s.Run("a JetStream store with no key_file is off", func() {
		d := s.deps()
		d.Config.NATS.Server.JetStream.KeyFile = ""
		keys := byName(pkikey.Keys(d))
		s.Equal(pkikey.StateOff, keys["jetstream"].State)
		s.Empty(keys["jetstream"].File)
	})

	s.Run("each key that cannot be read says why", func() {
		s.Require().NoError(s.fs.MkdirAll("/ctl", 0o700))
		s.Require().NoError(s.fs.WriteFile("/ctl/controller.pub", []byte("x"), 0o644))
		s.Require().NoError(s.fs.MkdirAll("/agt", 0o700))
		s.Require().NoError(s.fs.WriteFile("/agt/agent.skey", []byte("x"), 0o600))
		s.Require().NoError(s.fs.WriteFile("/agt/agent.kkey", []byte("x"), 0o600))
		s.Require().NoError(s.fs.WriteFile("/agt/agent.epub", []byte("not a key"), 0o640))
		s.Require().NoError(s.fs.MkdirAll("/nats", 0o700))
		s.Require().NoError(s.fs.WriteFile("/nats/js.key", []byte("  \n"), 0o600))
		s.Require().NoError(s.fs.MkdirAll("/v", 0o700))
		s.Require().NoError(s.fs.WriteFile("/v/default.key", []byte("short\n"), 0o600))
		d := s.deps()
		d.LookupEnv = func(string) (string, bool) { return "", false }
		keys := byName(pkikey.Keys(d))
		s.Equal(
			"unreadable: half a key pair: /ctl/controller.skey is not there",
			keys["controller"].State,
		)
		s.Equal("unreadable: half a key pair: /agt/agent.pub is not there", keys["agent"].State)
		s.Contains(keys["agent-encryption"].State, "unreadable: /agt/agent.epub: ")
		s.Equal("unreadable: /nats/js.key is empty", keys["jetstream"].State)
		s.Contains(keys["vault:default"].State, "unreadable: line 1")
		s.Equal(pkikey.StateNotMade, keys["vault:env"].State)
	})

	s.Run("a private encryption key with no public file says that the agent writes it", func() {
		s.Require().NoError(s.fs.MkdirAll("/agt", 0o700))
		s.Require().NoError(s.fs.WriteFile("/agt/agent.kkey", []byte("x"), 0o600))
		keys := byName(pkikey.Keys(s.deps()))
		s.Equal(
			"unreadable: /agt/agent.epub is not there: the agent writes it at its start",
			keys["agent-encryption"].State,
		)
	})

	s.Run("a file that this user cannot read is a row with no access, not an error", func() {
		d := s.deps()
		s.jetStreamKey()
		for _, n := range []string{"controller", "agent", "vault:default"} {
			_, err := pkikey.Create(context.Background(), d, pkikey.CreateInput{Name: n})
			s.Require().NoError(err)
		}
		d.FS = denied(s.fs, "/nats/js.key", "/agt/agent.kkey")
		got, err := pkikey.List(context.Background(), d, pkikey.ListInput{})
		s.Require().NoError(err)
		keys := byName(got.Items)
		s.Equal(pkikey.StateNoAccess, keys["jetstream"].State)
		// The public file has the key, so the private file needs no read.
		s.Equal(pkikey.StateOK, keys["agent-encryption"].State)
		agt := pki.New(s.fs, "/agt", "agent", pki.WithEncryptionKey())
		s.Require().NoError(agt.LoadOrGenerate(context.Background()))
		s.Equal(agt.EncryptionPublicKey(), keys["agent-encryption"].PublicKey)
		// The fingerprint of the admission, from the public files alone.
		s.Equal(agt.Fingerprint(), keys["agent"].Fingerprint)
	})

	s.Run("a private key that cannot be read", func() {
		d := s.deps()
		d.FS = failing(s.fs, avfs.FnStat)
		s.Equal("unreadable: injected", byName(pkikey.Keys(d))["controller"].State)
	})

	s.Run("a public key that is not PEM, or a file that cannot be read", func() {
		s.Require().NoError(s.fs.MkdirAll("/ctl", 0o700))
		s.Require().NoError(s.fs.WriteFile("/ctl/controller.skey", []byte("x"), 0o600))
		s.Require().NoError(s.fs.WriteFile("/ctl/controller.pub", []byte("x"), 0o644))
		s.Require().NoError(s.fs.MkdirAll("/agt/agent.skey", 0o700))
		s.Require().NoError(s.fs.WriteFile("/agt/agent.pub", []byte("x"), 0o644))
		keys := byName(pkikey.Keys(s.deps()))
		s.Contains(keys["controller"].State, "unreadable: /ctl/controller.pub: ")
		s.NotEqual(pkikey.StateNotMade, keys["agent"].State)
		s.Contains(keys["agent"].State, "unreadable")
	})
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name     string
		in       string
		make     []string
		identity func() (*identity.Identity, error)
		check    func(pkikey.Key)
		wantErr  string
	}{
		{
			name: "the agent's key has the machine ID and the command that admits it",
			in:   "agent", make: []string{"agent"},
			check: func(k pkikey.Key) {
				s.Equal("m-1", k.MachineID)
				s.Contains(
					k.Admit,
					"osapi client admission admit --machine-id m-1 --fingerprint "+k.Fingerprint,
				)
			},
		},
		{
			name:     "the agent's key with no identity has no machine ID and no admit command",
			in:       "agent",
			make:     []string{"agent"},
			identity: func() (*identity.Identity, error) { return nil, errors.New("no machine-id") },
			check: func(k pkikey.Key) {
				s.Empty(k.MachineID)
				s.Empty(k.Admit)
			},
		},
		{
			name: "another key is as list shows it",
			in:   "controller", make: []string{"controller"},
			check: func(k pkikey.Key) {
				s.Equal(pkikey.StateOK, k.State)
				s.Empty(k.Admit)
			},
		},
		{
			name:    "a key that is not on this host names create",
			in:      "controller",
			wantErr: "controller is not on this host: controller; make it with osapi pki key create --name controller: not made",
		},
		{
			name:    "a JetStream key that is not on this host names the first start of NATS",
			in:      "jetstream",
			wantErr: "jetstream is not on this host: nats; NATS makes it at its first start: not made",
		},
		{
			name:    "a name that no key has",
			in:      "nope",
			wantErr: "nope: no key with this name: list shows each",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps()
			if tc.identity != nil {
				d.Identity = tc.identity
			}
			for _, n := range tc.make {
				_, err := pkikey.Create(context.Background(), d, pkikey.CreateInput{Name: n})
				s.Require().NoError(err)
			}
			got, err := pkikey.Get(context.Background(), d, pkikey.GetInput{Name: tc.in})
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.check(got)
		})
	}
}

func (s *MethodsPublicTestSuite) TestCreate() {
	tests := []struct {
		name    string
		in      string
		setup   func(d *pkikey.Deps)
		wantErr string
		check   func(pkikey.Key)
		// wantNext is the step after the create.
		wantNext string
	}{
		{
			name:     "a vault key, audited by its ID",
			in:       "vault:default",
			wantNext: "keep a copy of the key apart from the backup of the values that it encrypts",
			check: func(k pkikey.Key) {
				s.Equal(pkikey.StateOK, k.State)
				s.Require().Len(s.audits, 1)
				s.Equal("key.create", s.audits[0].Action)
				s.Equal("key_id="+k.KeyID, s.audits[0].RequestSummary)
			},
		},
		{
			name:    "the JetStream key is refused: NATS makes it",
			in:      "jetstream",
			wantErr: "jetstream: osapi pki key create does not make this key: NATS makes it at its first start",
		},
		{
			name:     "the two keys of the agent, by the name of either",
			in:       "agent-encryption",
			wantNext: "admit this machine: osapi pki key get --name agent --json gives the command",
			check: func(k pkikey.Key) {
				s.Equal("agent", k.Name)
				s.Equal(pkikey.StateOK, k.State)
				s.Equal("fingerprint="+k.Fingerprint, s.audits[0].RequestSummary)
			},
		},
		{
			name: "the encryption key of an agent that has only its signing key",
			in:   "agent",
			setup: func(*pkikey.Deps) {
				s.Require().
					NoError(pki.New(s.fs, "/agt", "agent").LoadOrGenerate(context.Background()))
			},
			check: func(pkikey.Key) {
				x := byName(pkikey.Keys(s.deps()))["agent-encryption"]
				s.Equal(pkikey.StateOK, x.State)
			},
		},
		{
			name:     "a vault key",
			in:       "vault:default",
			check:    func(k pkikey.Key) { s.Equal(1, k.Keys) },
			wantNext: "keep a copy of the key apart from the backup of the values that it encrypts",
		},
		{
			name:     "the controller's key",
			in:       "controller",
			check:    func(k pkikey.Key) { s.Equal(pkikey.StateOK, k.State) },
			wantNext: "start the controller: it uses this key, and makes none",
		},
		{
			name: "the controller's key that is there names its rotate",
			in:   "controller",
			setup: func(*pkikey.Deps) {
				s.Require().
					NoError(pki.New(s.fs, "/ctl", "controller").LoadOrGenerate(context.Background()))
			},
			wantErr: "controller: the key exists: osapi pki key rotate --name controller makes the next key",
		},
		{
			name: "the agent's keys that are there name rotate",
			in:   "agent",
			setup: func(*pkikey.Deps) {
				s.Require().
					NoError(pki.New(s.fs, "/agt", "agent", pki.WithEncryptionKey()).LoadOrGenerate(context.Background()))
			},
			wantErr: "agent: the key exists: osapi pki key rotate --name agent makes new keys",
		},
		{
			name: "a vault key that is there names rotate",
			in:   "vault:default",
			setup: func(*pkikey.Deps) {
				_, err := natsvault.CreateKey(context.Background(), s.fs, "/v/default.key")
				s.Require().NoError(err)
			},
			wantErr: "vault:default: the key exists: osapi pki key rotate --name vault:default makes a new one",
		},
		{
			name: "a key that cannot be read is not replaced",
			in:   "vault:default",
			setup: func(*pkikey.Deps) {
				s.Require().NoError(s.fs.MkdirAll("/v", 0o700))
				s.Require().NoError(s.fs.WriteFile("/v/default.key", []byte("\n"), 0o600))
			},
			wantErr: "osapi does not replace a key that it cannot read",
		},
		{
			name:    "a vault with no key_file",
			in:      "vault:none",
			wantErr: `vault "none" has no key_file: set it to the file to write, or put the key in its key_env`,
		},
		{
			name:    "a vault key file that cannot be written",
			in:      "vault:default",
			setup:   func(d *pkikey.Deps) { d.FS = failing(s.fs, avfs.FnMkdirAll) },
			wantErr: "vault:default: make the directory of /v/default.key: ",
		},
		{
			name: "an agent key that pki cannot load",
			in:   "agent",
			setup: func(*pkikey.Deps) {
				s.Require().
					NoError(pki.New(s.fs, "/agt", "agent").LoadOrGenerate(context.Background()))
				s.Require().NoError(s.fs.WriteFile("/agt/agent.skey", []byte("not PEM"), 0o600))
			},
			wantErr: "make the agent key in /agt: ",
		},
		{name: "a name that no key has", in: "nope", wantErr: "nope: no key with this name"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps()
			if tc.setup != nil {
				tc.setup(&d)
			}
			got, err := pkikey.Create(context.Background(), d, pkikey.CreateInput{Name: tc.in})
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.check(got.Key)
			if tc.wantNext != "" {
				s.Equal([]pkikey.Step{{Step: tc.wantNext}}, got.Next)
			}
		})
	}
}

// newJSKey is the new JetStream key of the rotations, an example value.
var newJSKey = strings.Repeat("cd", 32)

// rotatedStore is a copy of the JetStream store that writes the new key, as
// storekey.Rotate does, and is res and err.
func (s *MethodsPublicTestSuite) rotatedStore(
	res storekey.Result,
	err error,
) func(context.Context, storekey.Rotation) (storekey.Result, error) {
	return func(_ context.Context, r storekey.Rotation) (storekey.Result, error) {
		s.Equal("/nats/js.key", r.KeyFile)
		s.Equal("/var/lib/osapi/nats", r.StoreDir)
		s.Equal(newJSKey, r.NewKey)
		if res.KeyID != "" {
			s.Require().NoError(s.fs.WriteFile(r.KeyFile, []byte(r.NewKey+"\n"), 0o640))
		}

		return res, err
	}
}

func (s *MethodsPublicTestSuite) TestRotate() {
	copied := storekey.Result{
		KeyID: storekey.ID(newJSKey),
		Streams: []storekey.Count{
			{Account: "$G", Stream: "JOBS", Messages: 3, Consumers: 2},
			{Account: "$G", Stream: "KV_facts", Messages: 2},
		},
	}
	tests := []struct {
		name    string
		in      string
		keyFile string
		setup   func(d *pkikey.Deps)
		wantErr string
		// agent is a rotation of the agent's keys, which has no values.
		agent bool
		// next is a rotation of the controller's key, which has a next key.
		next bool
		// jetstream is a rotation of the JetStream key, which has counts.
		jetstream bool
		// wantCode is the code of the audit entry of a row with an error.
		wantCode int
	}{
		{
			name: "a vault key, and each value again with it",
			in:   "vault:default",
			setup: func(*pkikey.Deps) {
				s.kv.EXPECT().KVStatus(gomock.Any(), "secrets").Return(nil, nil)
				s.kv.EXPECT().KVKeys(gomock.Any(), "secrets", "default.>").Return(nil, nil)
			},
		},
		{
			name: "the vault of no bucket",
			in:   "vault:default",
			setup: func(d *pkikey.Deps) {
				d.Config.NATS.Secrets.Bucket = ""
			},
			wantErr: `vault "default": nats.secrets.bucket is empty`,
		},
		{
			name: "a rotation that fails",
			in:   "vault:default",
			setup: func(*pkikey.Deps) {
				s.kv.EXPECT().KVStatus(gomock.Any(), "secrets").Return(nil, nil)
				s.kv.EXPECT().KVKeys(gomock.Any(), "secrets", "default.>").
					Return(nil, errors.New("timeout"))
			},
			wantErr: `vault "default": list default: timeout`,
		},
		{
			name: "a bucket that is not there",
			in:   "vault:default",
			setup: func(*pkikey.Deps) {
				s.kv.EXPECT().
					KVStatus(gomock.Any(), "secrets").
					Return(nil, jetstream.ErrBucketNotFound)
			},
			wantErr: `vault "default": open the bucket secrets: `,
		},
		{
			name: "NATS that does not answer",
			in:   "vault:default",
			setup: func(d *pkikey.Deps) {
				d.Dial = func(context.Context) (natsvault.KV, func(), error) {
					return nil, nil, errors.New("no route")
				}
			},
			wantErr: "no route",
		},
		{
			name:    "the JetStream key, copied to the new key in the file",
			in:      "jetstream",
			keyFile: "/nats/new.key",
			setup: func(d *pkikey.Deps) {
				d.RotateStore = s.rotatedStore(copied, nil)
			},
			jetstream: true,
		},
		{
			name:    "a rotation of the JetStream key that fails writes its entry with the error",
			in:      "jetstream",
			keyFile: "/nats/new.key",
			setup: func(d *pkikey.Deps) {
				d.RotateStore = s.rotatedStore(
					storekey.Result{},
					errors.New("start NATS: unit failed"),
				)
			},
			wantErr:  "start NATS: unit failed",
			wantCode: 500,
		},
		{
			name:    "a rotation of the JetStream key that leaves its directory writes its entry",
			in:      "jetstream",
			keyFile: "/nats/new.key",
			setup: func(d *pkikey.Deps) {
				d.RotateStore = s.rotatedStore(copied,
					errors.New("NATS runs with the new key, and /var/lib/osapi/nats/rotate stays"))
			},
			wantErr:  "NATS runs with the new key",
			wantCode: 200,
		},
		{
			name:    "a new key file that is not there",
			in:      "jetstream",
			keyFile: "/nats/missing.key",
			wantErr: "read the new key",
		},
		{
			name: "the controller's key, which starts a rotation",
			in:   "controller",
			setup: func(d *pkikey.Deps) {
				d.Config.NATS.State.Bucket = "agent-state"
				s.Require().
					NoError(pki.New(s.fs, "/ctl", "controller").LoadOrGenerate(context.Background()))
				s.kv.EXPECT().KVGet(gomock.Any(), "agent-state", pki.ControllerKeyStateKey).
					Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().
					KVCreate(gomock.Any(), "agent-state", pki.ControllerKeyStateKey, gomock.Any()).
					Return(uint64(1), nil)
			},
			next: true,
		},
		{
			name:    "the controller's key that is not on this host",
			in:      "controller",
			wantErr: "controller: osapi rotates the controller's key on the controller's host",
		},
		{
			name: "the controller's key with NATS that does not answer",
			in:   "controller",
			setup: func(d *pkikey.Deps) {
				s.Require().
					NoError(pki.New(s.fs, "/ctl", "controller").LoadOrGenerate(context.Background()))
				d.Dial = func(context.Context) (natsvault.KV, func(), error) {
					return nil, nil, errors.New("no route")
				}
			},
			wantErr: "no route",
		},
		{
			name: "the controller's key whose record does not write",
			in:   "controller",
			setup: func(d *pkikey.Deps) {
				d.Config.NATS.State.Bucket = "agent-state"
				s.Require().
					NoError(pki.New(s.fs, "/ctl", "controller").LoadOrGenerate(context.Background()))
				s.kv.EXPECT().KVGet(gomock.Any(), "agent-state", pki.ControllerKeyStateKey).
					Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().
					KVCreate(gomock.Any(), "agent-state", pki.ControllerKeyStateKey, gomock.Any()).
					Return(uint64(0), errors.New("timeout"))
			},
			wantErr: "write the controller key record: timeout",
		},
		{
			name: "the agent's keys, with the controller",
			in:   "agent",
			setup: func(d *pkikey.Deps) {
				s.Require().
					NoError(pki.New(s.fs, "/agt", "agent", pki.WithEncryptionKey()).LoadOrGenerate(context.Background()))
				d.RotateAgent = func(context.Context) (string, error) {
					s.Require().NoError(s.fs.Remove("/agt/agent.pub"))
					s.Require().NoError(s.fs.Remove("/agt/agent.skey"))
					s.Require().NoError(s.fs.Remove("/agt/agent.kkey"))
					s.Require().
						NoError(pki.New(s.fs, "/agt", "agent", pki.WithEncryptionKey()).LoadOrGenerate(context.Background()))

					return "", nil
				}
			},
			agent: true,
		},
		{
			name: "the agent's encryption key rotates with its signing key",
			in:   "agent-encryption",
			setup: func(d *pkikey.Deps) {
				s.Require().
					NoError(pki.New(s.fs, "/agt", "agent", pki.WithEncryptionKey()).LoadOrGenerate(context.Background()))
				d.RotateAgent = func(context.Context) (string, error) { return "", nil }
			},
			agent: true,
		},
		{
			name: "the controller refuses the agent's keys",
			in:   "agent",
			setup: func(d *pkikey.Deps) {
				s.Require().
					NoError(pki.New(s.fs, "/agt", "agent", pki.WithEncryptionKey()).LoadOrGenerate(context.Background()))
				d.RotateAgent = func(context.Context) (string, error) {
					return "", errors.New("the controller refused the rotation")
				}
			},
			wantErr: "the controller refused the rotation",
		},
		{
			name:    "the keys of an agent that is not made",
			in:      "agent",
			wantErr: "agent is not made: osapi rotates only the keys of an admitted agent",
		},
		{name: "a name that no key has", in: "nope", wantErr: "nope: no key with this name"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps()
			_, err := natsvault.CreateKey(context.Background(), s.fs, "/v/default.key")
			s.Require().NoError(err)
			s.jetStreamKey()
			s.Require().NoError(s.fs.WriteFile("/nats/new.key", []byte(newJSKey+"\n"), 0o600))
			if tc.setup != nil {
				tc.setup(&d)
			}
			got, err := pkikey.Rotate(context.Background(), d,
				pkikey.RotateInput{Name: tc.in, KeyFile: tc.keyFile})
			if tc.wantCode != 0 {
				s.Require().Len(s.audits, 1)
				s.Equal(tc.wantCode, s.audits[0].ResponseCode)
				s.Equal(
					tc.wantCode == 500,
					strings.Contains(s.audits[0].RequestSummary, tc.wantErr),
				)
			}
			s.Empty(audittest.Leaks(newJSKey, s.audits, nil))
			s.Empty(audittest.Leaks(strings.Repeat("ab", 32), s.audits, nil))
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(0, got.Values)
			s.Equal(tc.next, got.NextKey != "")
			step := "keep a copy of the new key apart from the backup of the values"
			switch {
			case tc.jetstream:
				step = "keep a copy of the new key apart from the backup of the store"
			case tc.agent:
				step = "in 10 seconds, the running agent uses the new keys: osapi client agent list"
			case tc.next:
				step = "watch the switch, and the agents that it waits for: osapi client pki key get"
			}
			s.Equal([]pkikey.Step{{Step: step}}, got.Next)
			s.Require().Len(s.audits, 1)
			s.Equal("key.rotate", s.audits[0].Action)
			if tc.jetstream {
				s.Equal(storekey.ID(newJSKey), got.Key.KeyID)
				s.Equal(2, got.Streams)
				s.Equal(uint64(5), got.Messages)
				s.Equal(2, got.Consumers)
				s.Equal(200, s.audits[0].ResponseCode)
				s.Equal("key_id="+storekey.ID(newJSKey)+" streams=2 messages=5 consumers=2",
					s.audits[0].RequestSummary)

				return
			}
			if tc.agent {
				s.Equal("agent", got.Key.Name)
				s.Equal(pkikey.StateOK, got.Key.State)

				return
			}
			if tc.next {
				s.Equal("controller", got.Key.Name)
				s.Equal(pkikey.StateOK, got.Key.State)

				return
			}
			s.Equal(1, got.Key.Keys)
		})
	}
}
