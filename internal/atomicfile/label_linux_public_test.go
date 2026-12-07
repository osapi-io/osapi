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

//go:build linux

package atomicfile_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/atomicfile"
)

type LabelPublicTestSuite struct {
	suite.Suite
}

func (s *LabelPublicTestSuite) TestReplace() {
	const attr = "user.osapi-test"

	tests := []struct {
		name  string
		label []byte
	}{
		{name: "when the file has a label, the new file has it", label: []byte("etc_t")},
		{name: "when the file has no label, the new file has none"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			defer atomicfile.SetLabelAttr(attr)()
			path := filepath.Join(s.T().TempDir(), "chrony.conf")
			s.Require().NoError(os.WriteFile(path, []byte("pool x\n"), 0o644))
			if tt.label != nil {
				err := unix.Setxattr(path, attr, tt.label, 0)
				if errors.Is(err, unix.ENOTSUP) {
					s.T().Skip("the filesystem of the temporary directory has no user attributes")
				}
				s.Require().NoError(err)
			}

			err := atomicfile.Replace(context.Background(), osfs.New(), path, []byte("pool y\n"))
			s.Require().NoError(err)

			buf := make([]byte, 64)
			n, err := unix.Getxattr(path, attr, buf)
			if tt.label == nil {
				s.ErrorIs(err, unix.ENODATA)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.label, buf[:n])
		})
	}
}

// labels is a fgetxattr that answers each label of labels in turn, two
// calls each: the size, then the label.
func labels(
	labels ...string,
) func(int, string, []byte) (int, error) {
	n := 0

	return func(_ int, _ string, dest []byte) (int, error) {
		label := labels[min(n/2, len(labels)-1)]
		n++
		if dest == nil {
			return len(label), nil
		}

		return copy(dest, label), nil
	}
}

func (s *LabelPublicTestSuite) TestReplaceWithLabels() {
	fail := errors.New("injected")
	failOnce := func(dest []byte) (int, error) {
		if dest == nil {
			return 5, nil
		}

		return 0, fail
	}

	tests := []struct {
		name    string
		get     func(int, string, []byte) (int, error)
		set     func(int, string, []byte, int) error
		wantErr string
	}{
		{
			name:    "when the size of the label cannot be read",
			get:     func(int, string, []byte) (int, error) { return 0, fail },
			wantErr: "read the label",
		},
		{
			name:    "when the label cannot be read",
			get:     func(_ int, _ string, dest []byte) (int, error) { return failOnce(dest) },
			wantErr: "read the label",
		},
		{
			name:    "when the new file has another label, and it cannot be set",
			get:     labels("etc_t", "tmp_t"),
			set:     func(int, string, []byte, int) error { return fail },
			wantErr: "set label",
		},
		{
			name: "when the new file has the same label, it is not set again",
			get:  labels("etc_t"),
			set:  func(int, string, []byte, int) error { return fail },
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			defer atomicfile.SetXattr(tt.get, tt.set)()
			path := filepath.Join(s.T().TempDir(), "chrony.conf")
			s.Require().NoError(os.WriteFile(path, []byte("pool x\n"), 0o644))

			err := atomicfile.Replace(context.Background(), osfs.New(), path, []byte("pool y\n"))
			if tt.wantErr == "" {
				s.NoError(err)

				return
			}
			s.ErrorContains(err, tt.wantErr)
			s.ErrorIs(err, fail)
		})
	}
}

func TestLabelPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(LabelPublicTestSuite))
}
