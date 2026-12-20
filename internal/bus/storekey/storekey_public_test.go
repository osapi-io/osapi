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

package storekey_test

import (
	"path/filepath"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/bus/storekey"
)

type StorekeyPublicTestSuite struct {
	suite.Suite
}

func (s *StorekeyPublicTestSuite) TestID() {
	tests := []struct {
		name         string
		key          string
		validateFunc func(got string)
	}{
		{
			name: "is the first 16 hex digits of the SHA-256 of the key",
			key:  "aaaa",
			validateFunc: func(got string) {
				s.Equal("61be55a8e2f6b4e1", got)
			},
		},
		{
			name: "a space around the key does not change it",
			key:  " aaaa\n",
			validateFunc: func(got string) {
				s.Equal("61be55a8e2f6b4e1", got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(storekey.ID(tt.key))
		})
	}
}

func (s *StorekeyPublicTestSuite) TestCheck() {
	const store = "/var/lib/osapi/nats"
	rot := filepath.Join(store, storekey.RotateDir)
	// starts checks a store that a server starts with, and whether a rotation
	// left rotate/.
	starts := func(wantLeft bool) func(bool, error) {
		return func(left bool, err error) {
			s.NoError(err)
			s.Equal(wantLeft, left)
		}
	}
	// unfinished checks a store that a rotation moved aside and did not
	// complete, with how to put it back.
	unfinished := func(left bool, err error) {
		s.False(left)
		s.ErrorIs(err, storekey.ErrUnfinished)
		s.ErrorContains(err, "move "+filepath.Join(rot, storekey.StreamsDir)+" back to")
	}
	tests := []struct {
		name string
		// files are the files of the store, by path.
		files        map[string]string
		dirs         []string
		key          string
		validateFunc func(left bool, err error)
	}{
		{
			name:         "a store with no rotation starts",
			key:          oldKey,
			validateFunc: starts(false),
		},
		{
			name: "a rotation that moved no store leaves only its directory",
			files: map[string]string{
				filepath.Join(rot, storekey.KeyIDFile): storekey.ID(newKey),
			},
			key:          oldKey,
			validateFunc: starts(true),
		},
		{
			name: "a rotation that wrote the new key starts on the new store",
			dirs: []string{filepath.Join(rot, storekey.StreamsDir)},
			files: map[string]string{
				filepath.Join(rot, storekey.KeyIDFile): storekey.ID(newKey) + "\n",
			},
			key:          newKey + "\n",
			validateFunc: starts(true),
		},
		{
			name: "a rotation that did not write the new key is an error",
			dirs: []string{filepath.Join(rot, storekey.StreamsDir)},
			files: map[string]string{
				filepath.Join(rot, storekey.KeyIDFile): storekey.ID(newKey),
			},
			key:          oldKey,
			validateFunc: unfinished,
		},
		{
			name:         "a moved store with no ID of a key is an error",
			dirs:         []string{filepath.Join(rot, storekey.StreamsDir)},
			key:          newKey,
			validateFunc: unfinished,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			fsys := memfs.New()
			s.Require().NoError(fsys.MkdirAll(store, 0o750))
			for _, d := range tt.dirs {
				s.Require().NoError(fsys.MkdirAll(d, 0o750))
			}
			for path, data := range tt.files {
				s.Require().NoError(fsys.MkdirAll(filepath.Dir(path), 0o750))
				s.Require().NoError(fsys.WriteFile(path, []byte(data), 0o640))
			}

			left, err := storekey.Check(fsys, store, tt.key)

			tt.validateFunc(left, err)
		})
	}
}

func TestStorekeyPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StorekeyPublicTestSuite))
}
