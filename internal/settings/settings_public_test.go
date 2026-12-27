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

package settings_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/settings"
	"github.com/osapi-io/osapi/internal/wiring"
)

type SettingsPublicTestSuite struct {
	suite.Suite
}

func (s *SettingsPublicTestSuite) TestOwn() {
	settings.Own("zzb", "zz b start", 2)
	settings.Own("zza", "zz a start", 1)

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a prefix is owned, it is its owner, with its defaults",
			validateFunc: func() {
				got, ok := settings.Of("zza")
				s.Require().True(ok)
				s.Equal(settings.Owner{Prefix: "zza", By: "zz a start", Defaults: 1}, got)
				_, ok = settings.Of("zzb")
				s.True(ok)
			},
		},
		{
			name: "when a prefix is not owned, it is not found",
			validateFunc: func() {
				_, ok := settings.Of("zznone")
				s.False(ok)
			},
		},
		{
			name: "when a prefix is owned two times, it is a wiring error, and the first owner stays",
			validateFunc: func() {
				//nolint:errcheck // it clears the errors of an earlier test
				_ = wiring.Take()
				settings.Own("zza", "zz again", 3)
				s.EqualError(wiring.Take(), `settings: zz a start and zz again both own "zza"`)
				got, _ := settings.Of("zza")
				s.Equal("zz a start", got.By)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *SettingsPublicTestSuite) TestDisown() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when by owns the prefix, the prefix is free again",
			validateFunc: func() {
				settings.Own("zzfree", "zz free start", 1)
				settings.Disown("zzfree", "zz free start")
				_, ok := settings.Of("zzfree")
				s.False(ok)
			},
		},
		{
			name: "when a different owner has the prefix, it stays",
			validateFunc: func() {
				settings.Own("zzkept", "zz kept start", 1)
				defer settings.Disown("zzkept", "zz kept start")
				settings.Disown("zzkept", "zz other start")
				got, ok := settings.Of("zzkept")
				s.Require().True(ok)
				s.Equal("zz kept start", got.By)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestSettingsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SettingsPublicTestSuite))
}
