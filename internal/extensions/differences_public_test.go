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
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type DifferencesPublicTestSuite struct {
	suite.Suite
}

func (s *DifferencesPublicTestSuite) TestDifferences() {
	ext := func(name, version string) types.Extension {
		return types.Extension{
			Name: name, Kind: types.ExtensionBehavior,
			Module: "github.com/acme/osapi-" + name, ModuleVersion: version, Sum: "h1:" + version,
		}
	}
	differs := func(e types.Extension, text string) types.Extension {
		e.Differs = text

		return e
	}
	tests := []struct {
		name         string
		agent        []types.Extension
		controller   []types.Extension
		validateFunc func(got []types.Extension)
	}{
		{
			name:       "when the two have the same extensions at one version, none differs",
			agent:      []types.Extension{ext("acme.raid", "v1.2.0"), ext("acme.backup", "v0.4.0")},
			controller: []types.Extension{ext("acme.backup", "v0.4.0"), ext("acme.raid", "v1.2.0")},
			validateFunc: func(got []types.Extension) {
				s.Equal(
					[]types.Extension{ext("acme.raid", "v1.2.0"), ext("acme.backup", "v0.4.0")},
					got,
				)
			},
		},
		{
			name:       "when the controller has another version, it names the version",
			agent:      []types.Extension{ext("acme.backup", "v0.4.0")},
			controller: []types.Extension{ext("acme.backup", "v0.5.0")},
			validateFunc: func(got []types.Extension) {
				s.Equal([]types.Extension{
					differs(ext("acme.backup", "v0.4.0"), "the controller has v0.5.0"),
				}, got)
			},
		},
		{
			name:       "when only the agent has one, it is only on this agent",
			agent:      []types.Extension{ext("acme.tape", "v0.1.0")},
			controller: []types.Extension{},
			validateFunc: func(got []types.Extension) {
				s.Equal([]types.Extension{
					differs(ext("acme.tape", "v0.1.0"), extensions.OnlyAgent),
				}, got)
			},
		},
		{
			name:       "when only the controller has one, it comes last with no version",
			agent:      []types.Extension{ext("acme.raid", "v1.2.0")},
			controller: []types.Extension{ext("acme.disk", "v0.2.0"), ext("acme.raid", "v1.2.0")},
			validateFunc: func(got []types.Extension) {
				s.Equal([]types.Extension{
					ext("acme.raid", "v1.2.0"),
					{
						Name:    "acme.disk",
						Kind:    types.ExtensionBehavior,
						Module:  "github.com/acme/osapi-acme.disk",
						Differs: extensions.OnlyController,
					},
				}, got)
			},
		},
		{
			name:  "when the agent has none, it does not change the list of the agent",
			agent: nil,
			validateFunc: func(got []types.Extension) {
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			agent := append([]types.Extension(nil), tc.agent...)
			got := extensions.Differences(tc.agent, tc.controller)
			s.Equal(agent, tc.agent)
			tc.validateFunc(got)
		})
	}
}

func TestDifferencesPublicTestSuite(t *testing.T) {
	suite.Run(t, new(DifferencesPublicTestSuite))
}
