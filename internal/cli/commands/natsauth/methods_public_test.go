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

package natsauth_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/cli/commands/natsauth"
	"github.com/osapi-io/osapi/internal/config"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

func (s *MethodsPublicTestSuite) deps() natsauth.Deps {
	var cfg config.Config
	cfg.Controller.NATS.Namespace = "osapi"
	cfg.NATS.Stream = config.NATSStream{Name: "JOBS", Subjects: "jobs.>"}

	return natsauth.Deps{FS: osfs.New(), Config: cfg}
}

// TestOperatorUpdate: an update signs the files of an operator setup again,
// with the same keys, and is audited as an update.
func (s *MethodsPublicTestSuite) TestOperatorUpdate() {
	ctx := context.Background()

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the files of operator create, again, with --print",
			validateFunc: func() {
				var entries []audit.Entry
				d := s.deps()
				w := auditmocks.NewMockWriter(gomock.NewController(s.T()))
				capture := func(_ context.Context, e audit.Entry) error {
					entries = append(entries, e)

					return nil
				}
				gomock.InOrder(
					w.EXPECT().
						Write(gomock.Any(), audittest.Action("natsauth.create")).
						DoAndReturn(capture),
					w.EXPECT().
						Write(gomock.Any(), audittest.Action("natsauth.update")).
						DoAndReturn(capture),
				)
				d.Audit = w.Write
				out := s.T().TempDir()
				_, err := natsauth.Operator(ctx, d, natsauth.CreateInput{Dir: out})
				s.Require().NoError(err)
				seed, err := os.ReadFile(filepath.Join(out, "account.nk"))
				s.Require().NoError(err)

				got, err := natsauth.OperatorUpdate(
					ctx,
					d,
					natsauth.UpdateInput{Dir: out, Print: true},
				)
				s.Require().NoError(err)
				s.Len(got.Files, 15)
				s.Contains(got.Server, "resolver_preload")
				s.Equal([]natsauth.Step{
					{Step: "restart the NATS server, which reads resolver.conf when it starts"},
					{Step: "restart the controller, for its new credentials"},
				}, got.Next)
				after, err := os.ReadFile(filepath.Join(out, "account.nk"))
				s.Require().NoError(err)
				s.Equal(seed, after)
				s.Require().Len(entries, 2)
				s.Equal("natsauth.update", entries[1].Action)
				s.Equal("type=operator files=15", entries[1].RequestSummary)
			},
		},
		{
			name: "a directory with no operator setup",
			validateFunc: func() {
				_, err := natsauth.OperatorUpdate(
					ctx,
					s.deps(),
					natsauth.UpdateInput{Dir: s.T().TempDir()},
				)
				s.ErrorContains(err, "read operator.nk")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodsPublicTestSuite) TestCreate() {
	ctx := context.Background()
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "password: the files, and the server's block with --print",
			validateFunc: func() {
				out := filepath.Join(s.T().TempDir(), "nats")
				got, err := natsauth.Password(
					ctx,
					s.deps(),
					natsauth.CreateInput{Dir: out, Print: true},
				)
				s.Require().NoError(err)
				s.Len(got.Files, 2)
				s.Contains(got.Server, "authorization")
				s.Equal([]natsauth.Step{
					{Step: "load the authorization block of nats-server.conf into the NATS config"},
					{
						Step: "give the controller its user, and the join its users, from nats-server.conf",
					},
					{Step: "osapi nats setup, as the setup user"},
				}, got.Next)
				info, err := os.Stat(out)
				s.Require().NoError(err)
				s.Equal("-rwx------", info.Mode().Perm().String())
			},
		},
		{
			name: "operator: no server part without --print",
			validateFunc: func() {
				got, err := natsauth.Operator(
					ctx,
					s.deps(),
					natsauth.CreateInput{Dir: s.T().TempDir()},
				)
				s.Require().NoError(err)
				s.Len(got.Files, 15)
				s.Empty(got.Server)
				s.Equal([]natsauth.Step{
					{
						Step: "include resolver.conf in the NATS config, and set max_control_line: 32KB",
					},
					{
						Step: "merge osapi-nats.yaml into the controller config, without its nats.server",
					},
					{Step: "osapi nats setup"},
				}, got.Next)
			},
		},
		{
			name: "nkey: a seed for each role and the server's block",
			validateFunc: func() {
				got, err := natsauth.NKey(
					ctx,
					s.deps(),
					natsauth.CreateInput{Dir: s.T().TempDir(), Print: true},
				)
				s.Require().NoError(err)
				s.Len(got.Files, 5)
				s.Contains(got.Server, "nkey:")
				s.Equal([]natsauth.Step{
					{Step: "load the authorization block of nats-server.conf into the NATS config"},
					{Step: "give the controller controller.nk, as osapi-nats.yaml shows"},
					{Step: "osapi nats setup, with setup.nk"},
				}, got.Next)
			},
		},
		{
			name: "a directory that is there gets the mode 0700",
			validateFunc: func() {
				out := filepath.Join(s.T().TempDir(), "nats")
				s.Require().NoError(os.Mkdir(out, 0o755))
				s.Require().NoError(os.Chmod(out, 0o755))

				_, err := natsauth.Password(ctx, s.deps(), natsauth.CreateInput{Dir: out})

				s.Require().NoError(err)
				info, err := os.Stat(out)
				s.Require().NoError(err)
				s.Equal("-rwx------", info.Mode().Perm().String())
			},
		},
		{
			name: "a directory whose mode cannot be set is the error",
			validateFunc: func() {
				base := memfs.New()
				vfs := failfs.New(base)
				s.Require().NoError(vfs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					_ *failfs.FailParam,
				) error {
					if fn == avfs.FnChmod {
						return errors.New("chmod: denied")
					}

					return nil
				}))
				d := s.deps()
				d.FS = vfs

				_, err := natsauth.Password(ctx, d, natsauth.CreateInput{Dir: "/nats"})

				s.ErrorContains(err, "set the mode of /nats: chmod: denied")
			},
		},
		{
			name: "a directory that cannot be made is the error",
			validateFunc: func() {
				file := filepath.Join(s.T().TempDir(), "file")
				s.Require().NoError(os.WriteFile(file, nil, 0o600))
				_, err := natsauth.Password(
					ctx,
					s.deps(),
					natsauth.CreateInput{Dir: filepath.Join(file, "nats")},
				)
				s.ErrorContains(err, "make ")
			},
		},
		{
			name: "a directory with the files of a setup is refused, and they stay",
			validateFunc: func() {
				dir := s.T().TempDir()
				_, err := natsauth.NKey(ctx, s.deps(), natsauth.CreateInput{Dir: dir})
				s.Require().NoError(err)
				before, err := os.ReadFile(filepath.Join(dir, "agent.nk"))
				s.Require().NoError(err)

				_, err = natsauth.NKey(ctx, s.deps(), natsauth.CreateInput{Dir: dir})

				s.ErrorContains(err, dir+" has a setup (setup.nk, controller.nk, agent.nk, "+
					"osapi-nats.yaml, nats-server.conf)")
				s.ErrorContains(err, "Give --force to replace it")
				after, err := os.ReadFile(filepath.Join(dir, "agent.nk"))
				s.Require().NoError(err)
				s.Equal(before, after)
			},
		},
		{
			name: "a directory with one file that a create writes is refused",
			validateFunc: func() {
				dir := s.T().TempDir()
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "account.nk"), nil, 0o600))

				_, err := natsauth.Operator(ctx, s.deps(), natsauth.CreateInput{Dir: dir})

				s.ErrorContains(err, dir+" has a setup (account.nk)")
			},
		},
		{
			name: "--force replaces the files of a setup",
			validateFunc: func() {
				dir := s.T().TempDir()
				_, err := natsauth.NKey(ctx, s.deps(), natsauth.CreateInput{Dir: dir})
				s.Require().NoError(err)
				before, err := os.ReadFile(filepath.Join(dir, "agent.nk"))
				s.Require().NoError(err)

				got, err := natsauth.NKey(
					ctx,
					s.deps(),
					natsauth.CreateInput{Dir: dir, Force: true},
				)

				s.Require().NoError(err)
				s.Len(got.Files, 5)
				after, err := os.ReadFile(filepath.Join(dir, "agent.nk"))
				s.Require().NoError(err)
				s.NotEqual(before, after)
			},
		},
		{
			name: "a file that cannot be checked is the error",
			validateFunc: func() {
				vfs := failfs.New(memfs.New())
				s.Require().NoError(vfs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					_ *failfs.FailParam,
				) error {
					if fn == avfs.FnStat {
						return errors.New("stat: denied")
					}

					return nil
				}))
				d := s.deps()
				d.FS = vfs

				_, err := natsauth.Password(ctx, d, natsauth.CreateInput{Dir: "/nats"})

				s.ErrorContains(err, "check /nats/osapi-nats.yaml: stat: denied")
			},
		},
		{
			name: "files that cannot be written are the error",
			validateFunc: func() {
				dir := s.T().TempDir()
				s.Require().NoError(os.MkdirAll(filepath.Join(dir, "osapi-nats.yaml", "x"), 0o700))
				_, err := natsauth.Password(
					ctx,
					s.deps(),
					natsauth.CreateInput{Dir: dir, Force: true},
				)
				s.Error(err)
			},
		},
		{
			name: "making credentials is a local change in the audit log, with the type and the count of files, and no secret (osapi-io/osapi#1453)",
			validateFunc: func() {
				var entries []audit.Entry
				d := s.deps()
				w := auditmocks.NewMockWriter(gomock.NewController(s.T()))
				w.EXPECT().Write(gomock.Any(), audittest.Action("natsauth.create")).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						entries = append(entries, e)

						return nil
					})
				d.Audit = w.Write
				out := s.T().TempDir()
				_, err := natsauth.Operator(context.Background(), d, natsauth.CreateInput{Dir: out})
				s.Require().NoError(err)
				s.Require().Len(entries, 1)
				s.Equal(audit.ActorLocal, entries[0].Actor)
				s.Equal("natsauth.create", entries[0].Action)
				s.Equal(out, entries[0].Target)
				s.Equal("type=operator files=15", entries[0].RequestSummary)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}
