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

package extensions_test

import (
	"runtime/debug"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type DeniedPublicTestSuite struct {
	suite.Suite
}

func (s *DeniedPublicTestSuite) TearDownSubTest() {
	extensions.ResetBuildInfo()
}

// at is the time of the entries of the tests.
var at = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

// denials are a deny list: acme.backup at v0.4.0, and acme.tape at each
// version.
var denials = []types.ExtensionDenial{
	{Name: "acme.backup", Version: "v0.4.0", Reason: "a bug", By: "alice", At: at},
	{Name: "acme.tape", Reason: "no tapes", By: "bob", At: at},
}

func (s *DeniedPublicTestSuite) TestDenied() {
	tests := []struct {
		name         string
		ext          string
		version      string
		validateFunc func(got *types.ExtensionDenial)
	}{
		{
			name: "when an entry disables the version, it is that entry",
			ext:  "acme.backup", version: "v0.4.0",
			validateFunc: func(got *types.ExtensionDenial) {
				s.Equal(&denials[0], got)
			},
		},
		{
			name: "when the entry is of another version, it is nil",
			ext:  "acme.backup", version: "v0.5.0",
			validateFunc: func(got *types.ExtensionDenial) {
				s.Nil(got)
			},
		},
		{
			name: "when an entry has no version, it disables each version",
			ext:  "acme.tape", version: "v9.0.0",
			validateFunc: func(got *types.ExtensionDenial) {
				s.Equal(&denials[1], got)
			},
		},
		{
			name: "when no entry has the name, it is nil",
			ext:  "acme.raid", version: "v1.2.0",
			validateFunc: func(got *types.ExtensionDenial) {
				s.Nil(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(extensions.Denied(denials, tc.ext, tc.version))
		})
	}
}

func (s *DeniedPublicTestSuite) TestRefusal() {
	tests := []struct {
		name         string
		ext          string
		version      string
		validateFunc func(got string)
	}{
		{
			name: "when an entry disables one version, the words name it, and the command that " +
				"turns it on",
			ext: "acme.backup", version: "v0.4.0",
			validateFunc: func(got string) {
				s.Equal("the extension acme.backup@v0.4.0 is disabled in the fleet, by alice at "+
					"2026-12-27T10:00:00Z: a bug; osapi client extension enable --name acme.backup "+
					"--version v0.4.0 turns it on", got)
			},
		},
		{
			name: "when an entry disables each version, the words have no version",
			ext:  "acme.tape", version: "v0.1.0",
			validateFunc: func(got string) {
				s.Equal("the extension acme.tape is disabled in the fleet, by bob at "+
					"2026-12-27T10:00:00Z: no tapes; osapi client extension enable --name "+
					"acme.tape turns it on", got)
			},
		},
		{
			name: "when no entry disables it, it is empty",
			ext:  "acme.backup", version: "v0.5.0",
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(extensions.Refusal(denials, tc.ext, tc.version))
		})
	}
}

func (s *DeniedPublicTestSuite) TestMark() {
	tests := []struct {
		name         string
		items        []types.Extension
		validateFunc func(got []types.Extension, items []types.Extension)
	}{
		{
			name: "when an entry disables an item at its version, the item has the entry",
			items: []types.Extension{
				{Name: "acme.backup", ModuleVersion: "v0.4.0"},
				{Name: "acme.backup", ModuleVersion: "v0.5.0"},
				{Name: "acme.tape"},
			},
			validateFunc: func(got []types.Extension, items []types.Extension) {
				s.Equal(&denials[0], got[0].Disabled)
				s.Nil(got[1].Disabled)
				s.Equal(&denials[1], got[2].Disabled)
				s.Nil(items[0].Disabled)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(extensions.Mark(tc.items, denials), tc.items)
		})
	}
}

func (s *DeniedPublicTestSuite) TestVersionOf() {
	tests := []struct {
		name         string
		ext          string
		validateFunc func(got string)
	}{
		{
			name: "when the binary has the extension, it is its module version",
			ext:  "acme.hello",
			validateFunc: func(got string) {
				s.Equal("v0.1.0", got)
			},
		},
		{
			name: "when the binary does not have it, it is empty",
			ext:  "acme.none",
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer registerParts()()
			extensions.SetBuildInfo(&debug.BuildInfo{
				Main: debug.Module{Path: osapiModule, Version: "v0.1.0"},
			})
			tc.validateFunc(extensions.VersionOf(tc.ext))
		})
	}
}

func TestDeniedPublicTestSuite(t *testing.T) { suite.Run(t, new(DeniedPublicTestSuite)) }
