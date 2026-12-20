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
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/bus/storekey"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/pkikey"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/validation"
)

type NewKeyPublicTestSuite struct {
	suite.Suite
}

func TestNewKeyPublicTestSuite(t *testing.T) {
	suite.Run(t, new(NewKeyPublicTestSuite))
}

func (s *NewKeyPublicTestSuite) TearDownSubTest() {
	validation.RegisterLookup(validation.RuleJetStreamNewKey, nil)
}

func (s *NewKeyPublicTestSuite) TestNewKeyRule() {
	const (
		store   = "/var/lib/osapi/nats"
		keyFile = "/var/lib/osapi/nats/pki/jetstream/jetstream.key"
		newFile = "/home/ops/jetstream.new"
		rotDir  = store + "/rotate"
	)
	oldKey := strings.Repeat("ab", 32)
	// passes checks an input that the rule takes.
	passes := func(err error) {
		s.NoError(err)
	}
	// refused checks an input that the rule refuses with want.
	refused := func(want string) func(error) {
		return func(err error) {
			s.ErrorContains(err, want)
		}
	}
	tests := []struct {
		name string
		in   pkikey.RotateInput
		// setup changes the host of the row.
		setup        func(d *pkikey.Deps)
		validateFunc func(err error)
	}{
		{
			name:         "a new key for the store passes",
			in:           pkikey.RotateInput{Name: "jetstream", KeyFile: newFile},
			validateFunc: passes,
		},
		{
			name:         "a key of another name with no file passes",
			in:           pkikey.RotateInput{Name: "vault:default"},
			validateFunc: passes,
		},
		{
			name:         "a key of another name refuses a file",
			in:           pkikey.RotateInput{Name: "vault:default", KeyFile: newFile},
			validateFunc: refused("--key-file: only the jetstream key takes --key-file"),
		},
		{
			name:         "the jetstream key needs a file",
			in:           pkikey.RotateInput{Name: "jetstream"},
			validateFunc: refused("--key-file: the jetstream key needs the file of the new key"),
		},
		{
			name: "a store with no key is refused",
			in:   pkikey.RotateInput{Name: "jetstream", KeyFile: newFile},
			setup: func(d *pkikey.Deps) {
				d.Config.NATS.Server.JetStream.KeyFile = ""
			},
			validateFunc: refused(
				"the store has no key: nats.server.jetstream.key_file is not set",
			),
		},
		{
			name:         "a new key file that is not there is refused",
			in:           pkikey.RotateInput{Name: "jetstream", KeyFile: "/home/ops/missing"},
			validateFunc: refused("read the new key"),
		},
		{
			name: "a file with no key of 32 bytes as hex is refused",
			in:   pkikey.RotateInput{Name: "jetstream", KeyFile: newFile},
			setup: func(d *pkikey.Deps) {
				s.Require().NoError(d.FS.WriteFile(newFile, []byte("not-a-key\n"), 0o600))
			},
			validateFunc: refused(newFile + " has no key of 32 bytes as hex"),
		},
		{
			name: "a store whose key cannot be read is refused",
			in:   pkikey.RotateInput{Name: "jetstream", KeyFile: newFile},
			setup: func(d *pkikey.Deps) {
				s.Require().NoError(d.FS.Remove(keyFile))
			},
			validateFunc: refused("the store has no key in " + keyFile),
		},
		{
			name: "the key that the store has now is refused",
			in:   pkikey.RotateInput{Name: "jetstream", KeyFile: newFile},
			setup: func(d *pkikey.Deps) {
				s.Require().NoError(d.FS.WriteFile(newFile, []byte(oldKey+"\n"), 0o600))
			},
			validateFunc: refused("has the key that the store has now"),
		},
		{
			name: "a rotation that did not complete is refused with how to put the store back",
			in:   pkikey.RotateInput{Name: "jetstream", KeyFile: newFile},
			setup: func(d *pkikey.Deps) {
				s.Require().NoError(d.FS.MkdirAll(rotDir+"/jetstream", 0o750))
				s.Require().NoError(d.FS.WriteFile(rotDir+"/key_id",
					[]byte(storekey.ID(strings.Repeat("ef", 32))), 0o640))
			},
			validateFunc: refused("move " + rotDir + "/jetstream back to " + store + "/jetstream"),
		},
		{
			name: "a rotation that left its directory is refused",
			in:   pkikey.RotateInput{Name: "jetstream", KeyFile: newFile},
			setup: func(d *pkikey.Deps) {
				s.Require().NoError(d.FS.MkdirAll(rotDir+"/jetstream", 0o750))
				s.Require().NoError(d.FS.WriteFile(rotDir+"/key_id",
					[]byte(storekey.ID(oldKey)), 0o640))
			},
			validateFunc: refused("a rotation left " + rotDir),
		},
		{
			name: "a host where osapi-nats does not run is refused",
			in:   pkikey.RotateInput{Name: "jetstream", KeyFile: newFile},
			setup: func(d *pkikey.Deps) {
				d.Unit = func(context.Context, string) error { return errors.New("inactive") }
			},
			validateFunc: refused("no osapi-nats unit runs the server on this host"),
		},
		{
			name: "a file system with less free space than the store is refused",
			in:   pkikey.RotateInput{Name: "jetstream", KeyFile: newFile},
			setup: func(d *pkikey.Deps) {
				d.Free = func(context.Context, string) (uint64, error) { return 10, nil }
			},
			validateFunc: refused(
				"the file system of " + store + " has 10 bytes free, and the store has 16",
			),
		},
		{
			name: "a store whose size cannot be read is refused",
			in:   pkikey.RotateInput{Name: "jetstream", KeyFile: newFile},
			setup: func(d *pkikey.Deps) {
				d.FS = failing(d.FS, avfs.FnWalkDir)
			},
			validateFunc: refused(
				"osapi could not read the key, the store or the unit of NATS: try again",
			),
		},
		{
			name: "free space that cannot be read is refused",
			in:   pkikey.RotateInput{Name: "jetstream", KeyFile: newFile},
			setup: func(d *pkikey.Deps) {
				d.Free = func(context.Context, string) (uint64, error) {
					return 0, errors.New("df failed")
				}
			},
			validateFunc: refused(
				"osapi could not read the key, the store or the unit of NATS: try again",
			),
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			fsys := memfs.New()
			s.Require().NoError(fsys.MkdirAll(store+"/pki/jetstream", 0o750))
			s.Require().NoError(fsys.MkdirAll(store+"/jetstream/$G/streams/JOBS", 0o750))
			s.Require().NoError(fsys.WriteFile(store+"/jetstream/$G/streams/JOBS/1.blk",
				[]byte(strings.Repeat("x", 16)), 0o640))
			s.Require().NoError(fsys.WriteFile(keyFile, []byte(oldKey+"\n"), 0o640))
			s.Require().NoError(fsys.MkdirAll("/home/ops", 0o750))
			s.Require().NoError(fsys.WriteFile(newFile, []byte(newJSKey+"\n"), 0o600))
			var c config.Config
			c.NATS.Server.StoreDir = store
			c.NATS.Server.JetStream.KeyFile = keyFile
			d := pkikey.Deps{
				FS:     fsys,
				Config: c,
				Unit:   func(context.Context, string) error { return nil },
				Free:   func(context.Context, string) (uint64, error) { return 1 << 30, nil },
			}
			if tt.setup != nil {
				tt.setup(&d)
			}
			validation.RegisterLookup(validation.RuleJetStreamNewKey,
				pkikey.NewKeyRule(func() pkikey.Deps { return d }))

			err := command.Check(context.Background(), tt.in)

			tt.validateFunc(err)
		})
	}
}
