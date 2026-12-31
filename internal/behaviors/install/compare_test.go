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

package install

import (
	"context"
	"encoding/json"
	"fmt"
	iofs "io/fs"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/provider/localstate"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type CompareTestSuite struct {
	suite.Suite
}

func TestCompareTestSuite(t *testing.T) {
	suite.Run(t, new(CompareTestSuite))
}

func (s *CompareTestSuite) TearDownSubTest() {
	readFile = origReadFile
}

// key is a line of a key of the trust, as a file of it holds one.
const key = "SUAKEYOFTHETRUSTTHATNOOUTPUTHOLDS0123456789"

// trustHost writes the files of the trust of a controller on fs: the
// credentials of NATS, each with key, and the public key of the controller,
// with their copies as the install writes them, but those of differ, with
// other content. With accounts, the host has the users and the groups of
// the install, which own each file.
func (s *CompareTestSuite) trustHost(
	fs avfs.VFS,
	accounts bool,
	differ ...string,
) {
	write := func(path string, body string, mode iofs.FileMode) {
		s.Require().NoError(fs.MkdirAll(filepath.Dir(path), 0o755))
		s.Require().NoError(fs.WriteFile(path, []byte(body), mode))
		s.Require().NoError(fs.Chmod(path, mode))
	}
	for _, name := range credentials {
		write(filepath.Join(natsAuth, name), key+name, 0o600)
		body := key + name
		if slices.Contains(differ, name) {
			body = "other"
		}
		write(filepath.Join(controllerAuth, name), body, 0o640)
	}
	write(filepath.Join(SignerDir, controllerPub), key, 0o644)
	write(filepath.Join(NATSKeyDir, controllerPub), key, 0o644)
	if !accounts {
		return
	}
	info, err := fs.Lstat(filepath.Join(SignerDir, controllerPub))
	s.Require().NoError(err)
	st := fs.ToSysStat(info)
	var passwd, groups string
	for _, u := range []string{initsys.ControllerUser, initsys.NATSUser} {
		passwd += fmt.Sprintf("%s:x:%d:%d::/:/sbin/nologin\n", u, st.Uid(), st.Gid())
	}
	for _, g := range []string{Admin, initsys.NATSUser} {
		groups += fmt.Sprintf("%s:x:%d:\n", g, st.Gid())
	}
	write("/etc/passwd", passwd, 0o644)
	write("/etc/group", groups, 0o644)
}

// TestCompareStep: compare gives the state of each file of the trust that
// the plan needs, and no content of one.
func (s *CompareTestSuite) TestCompareStep() {
	all := []string{"nats", "controller", "agent"}
	tests := []struct {
		name         string
		platform     behavior.PlatformName
		in           CompareStepInput
		setup        func(fs avfs.VFS)
		validateFunc func(c Compared, err error)
	}{
		{
			name:     "when the chain does not build, it is the error and nothing is read",
			platform: "darwin",
			validateFunc: func(c Compared, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
				s.Empty(c.Files)
			},
		},
		{
			name: "when the host has no file of the trust, each directory of the trust is " +
				"absent, and no copy is there",
			platform: behavior.PlatformLinux,
			in:       CompareStepInput{Components: all},
			validateFunc: func(c Compared, err error) {
				s.Require().NoError(err)
				s.ElementsMatch([]TrustFile{
					{Path: filepath.Join(natsAuth, accountJWT), State: Absent},
					{Path: NATSStoreDir, State: Absent},
					{Path: NATSKeyDir, State: Absent},
					{Path: natsTLS, State: Absent},
					{Path: natsJetStream, State: Absent},
					{Path: ControllerKeyDir, State: Absent},
					{Path: controllerAuth, State: Absent},
					{Path: SignerDir, State: Absent},
					{Path: AgentKeyDir, State: Absent},
				}, c.Files)
			},
		},
		{
			name: "when the copies of the trust are as the install writes them, each is same, " +
				"and the output holds no part of a key",
			platform: behavior.PlatformLinux,
			in:       CompareStepInput{Components: []string{"controller"}},
			setup:    func(fs avfs.VFS) { s.trustHost(fs, true) },
			validateFunc: func(c Compared, err error) {
				s.Require().NoError(err)
				want := make([]TrustFile, 0, 1+len(credentials))
				want = append(want, TrustFile{
					Path: filepath.Join(NATSKeyDir, controllerPub), State: Same,
				})
				for _, name := range credentials {
					want = append(want, TrustFile{
						Path: filepath.Join(controllerAuth, name), State: Same,
					})
				}
				s.Subset(c.Files, want)
				data, err := json.Marshal(c)
				s.Require().NoError(err)
				s.NotContains(string(data), key[:16])
			},
		},
		{
			name:     "when a copy differs and the account of NATS is old, each is differs",
			platform: behavior.PlatformLinux,
			in:       CompareStepInput{Components: []string{"nats", "controller"}},
			setup:    func(fs avfs.VFS) { s.trustHost(fs, true, controllerCreds) },
			validateFunc: func(c Compared, err error) {
				s.Require().NoError(err)
				s.Subset(c.Files, []TrustFile{
					{Path: filepath.Join(controllerAuth, controllerCreds), State: Differs},
					{Path: filepath.Join(controllerAuth, systemCreds), State: Same},
					{Path: filepath.Join(natsAuth, accountJWT), State: Differs},
				})
			},
		},
		{
			name:     "when the owner of a copy does not read, it is the error",
			platform: behavior.PlatformLinux,
			in:       CompareStepInput{Components: []string{"controller"}},
			setup: func(fs avfs.VFS) {
				s.trustHost(fs, false)
				// A directory in place of the list of users does not read.
				s.Require().NoError(fs.MkdirAll("/etc/passwd", 0o755))
			},
			validateFunc: func(_ Compared, err error) {
				s.Error(err)
			},
		},
		{
			name:     "when the config of NATS does not read, it is the error",
			platform: behavior.PlatformLinux,
			in:       CompareStepInput{Components: []string{"nats"}},
			setup: func(fs avfs.VFS) {
				s.trustHost(fs, true)
				// A directory in place of the config does not read.
				s.Require().NoError(fs.MkdirAll(NATSConfig, 0o755))
			},
			validateFunc: func(_ Compared, err error) {
				s.Error(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			if tc.setup != nil {
				tc.setup(fs)
			}
			readFile = func(_ context.Context, dir string, name string) ([]byte, error) {
				return fs.ReadFile(filepath.Join(dir, name))
			}
			tc.validateFunc(compareStep(context.Background(), behavior.Host{
				Platform: tc.platform, FS: fs, Logger: slog.Default(),
				FileState: localstate.New(fs, localstate.Dir),
			}, tc.in))
		})
	}
}
