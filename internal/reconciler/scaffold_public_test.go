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

package reconciler_test

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/reconciler"
)

// update rewrites the scaffold's golden files from the current scaffold:
//
//	go test ./internal/reconciler -run TestScaffoldPublicTestSuite -update
var update = flag.Bool("update", false, "rewrite the scaffold's golden files")

const allGo = `// Package all registers each reconciler, one blank import each.
package all

import (
	// Each import registers its reconciler.
	_ "github.com/osapi-io/osapi/internal/reconcilers/hostname"
)
`

type ScaffoldPublicTestSuite struct {
	suite.Suite
}

func (s *ScaffoldPublicTestSuite) TearDownSubTest() {
	reconciler.ResetScaffold()
	reconciler.ResetScaffoldNow()
	reconciler.ResetHostFS()
}

// checkout makes a minimal osapi checkout: its go.mod and the registry.
func (s *ScaffoldPublicTestSuite) checkout(
	all string,
) string {
	root := s.T().TempDir()
	s.Require().NoError(os.WriteFile(filepath.Join(root, "go.mod"),
		[]byte("module github.com/osapi-io/osapi\n\ngo 1.25\n"), 0o644))
	dir := filepath.Join(root, "internal", "reconcilers", "all")
	s.Require().NoError(os.MkdirAll(dir, 0o755))
	if all != "" {
		s.Require().NoError(os.WriteFile(filepath.Join(dir, "all.go"), []byte(all), 0o644))
	}

	return root
}

func (s *ScaffoldPublicTestSuite) TestScaffold() {
	tests := []struct {
		name         string
		year         int
		validateFunc func(root string, files []string)
	}{
		{
			name: "when it writes, each file is the same as its golden file",
			year: 2026,
			validateFunc: func(root string, files []string) {
				for _, rel := range files {
					got, err := os.ReadFile(filepath.Join(root, rel))
					s.Require().NoError(err)
					golden := filepath.Join("testdata", "scaffold", rel+".golden")
					if *update {
						s.Require().NoError(os.MkdirAll(filepath.Dir(golden), 0o755))
						s.Require().NoError(os.WriteFile(golden, got, 0o644))
					}
					want, err := os.ReadFile(golden)
					s.Require().NoError(err)
					s.Equal(string(want), string(got))
				}
			},
		},
		{
			name: "when it writes, each Go line fits in the 100 columns of golines, a tab as 4",
			year: 2026,
			validateFunc: func(root string, files []string) {
				var long []string
				for _, rel := range files {
					got, err := os.ReadFile(filepath.Join(root, rel))
					s.Require().NoError(err)
					for i, line := range strings.Split(string(got), "\n") {
						code := strings.TrimSpace(line)
						if strings.HasPrefix(code, "//") || strings.Contains(code, "`") {
							continue
						}
						if len(strings.ReplaceAll(line, "\t", "    ")) > 100 {
							long = append(long, fmt.Sprintf("%s:%d", rel, i+1))
						}
					}
				}
				s.Empty(long)
			},
		},
		{
			name: "when it writes in a year, a new file has that year",
			year: 2031,
			validateFunc: func(root string, files []string) {
				got, err := os.ReadFile(filepath.Join(root, files[0]))
				s.Require().NoError(err)
				s.Equal("// Copyright (c) 2031 John Dewey", strings.SplitN(string(got), "\n", 2)[0])
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			reconciler.SetScaffoldNow(func() time.Time {
				return time.Date(tc.year, time.January, 1, 0, 0, 0, 0, time.UTC)
			})
			root := s.checkout(allGo)

			files, err := reconciler.Scaffold(
				context.Background(),
				root,
				"stale",
				"Deletes each machine that is offline for too long.",
			)
			s.Require().NoError(err)

			tc.validateFunc(root, files)
		})
	}

	errorsTests := []struct {
		name    string
		setup   func() string
		rname   string
		does    string
		wantErr string
	}{
		{
			name:    "when the name is not a Go package name",
			setup:   func() string { return s.checkout(allGo) },
			rname:   "Sta-le",
			does:    "x",
			wantErr: "must be lowercase letters and digits",
		},
		{
			name:    "when the description is empty",
			setup:   func() string { return s.checkout(allGo) },
			rname:   "stale",
			wantErr: "description must be one line",
		},
		{
			name:    "when the description has two lines",
			setup:   func() string { return s.checkout(allGo) },
			rname:   "stale",
			does:    "one\ntwo",
			wantErr: "description must be one line",
		},
		{
			name:    "when the root is not an osapi checkout",
			setup:   func() string { return s.T().TempDir() },
			rname:   "stale",
			does:    "x",
			wantErr: `is not an osapi checkout: the first line of its go.mod must be "module github.com/osapi-io/osapi"`,
		},
		{
			name: "when the reconciler exists already",
			setup: func() string {
				root := s.checkout(allGo)
				s.Require().
					NoError(os.MkdirAll(filepath.Join(root, "internal", "reconcilers", "stale"), 0o755))

				return root
			},
			rname:   "stale",
			does:    "x",
			wantErr: "already exists",
		},
		{
			name:    "when the registry is missing",
			setup:   func() string { return s.checkout("") },
			rname:   "stale",
			does:    "x",
			wantErr: "no such file",
		},
		{
			name:    "when the registry has no import block",
			setup:   func() string { return s.checkout("package all\n") },
			rname:   "stale",
			does:    "x",
			wantErr: "has no import block",
		},
		{
			name: "when a generated file is not Go",
			setup: func() string {
				reconciler.SetScaffoldFailing()

				return s.checkout(allGo)
			},
			rname:   "stale",
			does:    "x",
			wantErr: "bad.go",
		},
		{
			name: "when a file cannot be written",
			setup: func() string {
				root := s.checkout(allGo)
				dir := filepath.Join(root, "internal", "reconcilers")
				s.Require().NoError(os.Chmod(dir, 0o555))
				s.T().Cleanup(func() { s.NoError(os.Chmod(dir, 0o755)) })

				return root
			},
			rname:   "stale",
			does:    "x",
			wantErr: "permission denied",
		},
		{
			name: "when the registry cannot be written",
			setup: func() string {
				root := s.checkout(allGo)
				reconciler.SetHostFS(renameFails("all.go"))

				return root
			},
			rname:   "stale",
			does:    "x",
			wantErr: "injected rename error",
		},
	}

	for _, tc := range errorsTests {
		s.Run(tc.name, func() {
			root := tc.setup()

			_, err := reconciler.Scaffold(context.Background(), root, tc.rname, tc.does)

			s.ErrorContains(err, tc.wantErr)
		})
	}
}

// renameFails is a filesystem of the host that fails each rename to a path
// that ends with suffix, as a full disk fails the last step of an atomic
// write.
func renameFails(
	suffix string,
) avfs.VFS {
	vfs := failfs.New(osfs.NewWithNoIdm())
	//nolint:errcheck // SetFailFunc always returns nil
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, fn avfs.FnVFS, p *failfs.FailParam) error {
		if fn == avfs.FnRename && strings.HasSuffix(p.NewPath, suffix) {
			return errors.New("injected rename error")
		}

		return nil
	})

	return vfs
}

func TestScaffoldPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ScaffoldPublicTestSuite))
}
