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
package agentprivileged_test

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/cli/commands/agentprivileged"
)

type MethodsPublicTestSuite struct {
	suite.Suite
	fs     avfs.VFS
	groups [][]string
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

func (s *MethodsPublicTestSuite) SetupSuite() {
	behavior.Reset()
	files := behavior.Register(behavior.Define("files", "Files", behavior.Node,
		behavior.Internal, behavior.Groups("adm")))
	behavior.Register(behavior.Define("sysctl", "Kernel parameters", behavior.Node,
		behavior.Requires(files)))
	behavior.Register(behavior.Define("hostname", "Hostname", behavior.Node))
}

func (s *MethodsPublicTestSuite) TearDownSuite() {
	behavior.Reset()
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.fs = memfs.New()
	s.groups = nil
}

const enabled = "/etc/osapi-privileged/enabled"

// deps are root's, with groups that change when changed.
func (s *MethodsPublicTestSuite) deps(
	changed bool,
	err error,
) agentprivileged.Deps {
	return agentprivileged.Deps{
		FS:      s.fs,
		GOOS:    "linux",
		EUID:    func() int { return 0 },
		Enabled: enabled,
		Groups: func(_ context.Context, groups []string) (bool, error) {
			s.groups = append(s.groups, groups)

			return changed, err
		},
	}
}

// noWrite is a file system that cannot write.
type noWrite struct {
	avfs.VFS
}

// noMkdir is a file system that cannot make a directory.
type noMkdir struct {
	avfs.VFS
}

func (noMkdir) MkdirAll(string, fs.FileMode) error { return errors.New("read-only") }

func (noWrite) WriteFile(string, []byte, fs.FileMode) error { return errors.New("read-only") }

// row is a row of the tests of Enable, Disable and List.
type row struct {
	name     string
	changed  bool
	applyErr error
	names    []string
	// setup changes the dependencies of the row.
	setup        func(d *agentprivileged.Deps)
	validateFunc func(got agentprivileged.ListOutput, err error)
}

func (s *MethodsPublicTestSuite) TestEnable() {
	tests := []row{
		{
			name:    "when behaviors are added, each behavior that they use is granted",
			changed: true,
			names:   []string{"sysctl", "hostname", "sysctl"},
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"hostname", "sysctl"}, got.Enabled)
				s.Equal([]string{"files", "hostname", "sysctl"}, got.Granted)
				s.Contains(got.Next, "the agent restarted")
				s.Equal([][]string{{"adm"}}, s.groups)
				data, err := avfs.ReadFile(s.fs, enabled)
				s.Require().NoError(err)
				s.Contains(string(data), "\nhostname\nsysctl\n")
			},
		},
		{
			name:  "when the groups do not change, the agent does not restart",
			names: []string{"hostname"},
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Empty(got.Next)
				s.Equal([][]string{nil}, s.groups)
			},
		},
		{
			name:  "when osapi does not have the behavior",
			names: []string{"nope"},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.ErrorContains(err, "no behavior nope")
			},
		},
		{
			name:  "when the user is not root",
			names: []string{"x"},
			setup: func(d *agentprivileged.Deps) {
				d.EUID = func() int { return 501 }
			},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.ErrorIs(err, agentprivileged.ErrNotRoot)
			},
		},
		{
			name:  "when the list cannot be read",
			names: []string{"hostname"},
			setup: func(*agentprivileged.Deps) {
				s.Require().NoError(s.fs.MkdirAll(enabled, 0o755))
			},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.ErrorContains(err, "read "+enabled)
			},
		},
		{
			name:  "when the directory cannot be made",
			names: []string{"hostname"},
			setup: func(d *agentprivileged.Deps) {
				d.FS = noMkdir{s.fs}
			},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.ErrorContains(err, "make the directory of "+enabled+": read-only")
			},
		},
		{
			name:  "when the list cannot be written",
			names: []string{"hostname"},
			setup: func(d *agentprivileged.Deps) {
				d.FS = noWrite{s.fs}
			},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.ErrorContains(err, "write "+enabled+": read-only")
			},
		},
		{
			name:     "when the groups cannot be applied",
			applyErr: errors.New("no unit"),
			names:    []string{"hostname"},
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.ErrorContains(err, "apply the groups to the agent's unit: no unit")
				s.Equal([]string{"hostname"}, got.Enabled)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps(tc.changed, tc.applyErr)
			if tc.setup != nil {
				tc.setup(&d)
			}

			tc.validateFunc(
				agentprivileged.Enable(
					context.Background(),
					d,
					agentprivileged.NamesInput{Names: tc.names},
				),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestDisable() {
	tests := []row{
		{
			name:  "when behaviors are removed, one that is not enabled is not an error",
			names: []string{"sysctl", "nope"},
			setup: func(d *agentprivileged.Deps) {
				_, err := agentprivileged.Enable(context.Background(), *d,
					agentprivileged.NamesInput{Names: []string{"sysctl", "hostname"}})
				s.Require().NoError(err)
			},
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"hostname"}, got.Enabled)
				s.Equal([]string{"hostname"}, got.Granted)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps(tc.changed, tc.applyErr)
			if tc.setup != nil {
				tc.setup(&d)
			}

			tc.validateFunc(
				agentprivileged.Disable(
					context.Background(),
					d,
					agentprivileged.NamesInput{Names: tc.names},
				),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	tests := []row{
		{
			name: "when there is no list, nothing is enabled",
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{}, got.Enabled)
				s.Equal([]string{}, got.Granted)
			},
		},
		{
			name: "when there is a list, it gives the list and what it grants",
			setup: func(*agentprivileged.Deps) {
				s.Require().NoError(s.fs.MkdirAll("/etc/osapi-privileged", 0o755))
				s.Require().NoError(avfs.WriteFile(s.fs, enabled, []byte("# x\nsysctl\n"), 0o644))
			},
			validateFunc: func(got agentprivileged.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"sysctl"}, got.Enabled)
				s.Equal([]string{"files", "sysctl"}, got.Granted)
			},
		},
		{
			name: "when the list cannot be read",
			setup: func(*agentprivileged.Deps) {
				s.Require().NoError(s.fs.MkdirAll(enabled, 0o755))
			},
			validateFunc: func(_ agentprivileged.ListOutput, err error) {
				s.ErrorContains(err, "read "+enabled)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps(tc.changed, tc.applyErr)
			if tc.setup != nil {
				tc.setup(&d)
			}

			tc.validateFunc(
				agentprivileged.List(context.Background(), d, agentprivileged.ListInput{}),
			)
		})
	}
}
