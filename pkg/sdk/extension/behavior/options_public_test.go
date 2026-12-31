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

package behavior_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type OptionsPublicTestSuite struct {
	suite.Suite
}

func (s *OptionsPublicTestSuite) SetupTest() {
	internalbehavior.Reset()
}

func (s *OptionsPublicTestSuite) TearDownTest() {
	internalbehavior.Reset()
}

// defOf is the internal definition of a behavior with opts.
func defOf(
	opts ...behavior.Option,
) *internalbehavior.Behavior {
	b := behavior.Register(behavior.Define("acme.options", "x", opts...))

	return internalbehavior.Lookup(b.Name())
}

type tagged struct {
	Key string `json:"key" validate:"acme_key"`
}

// requestTagged has a field with a rule that holds only a request.
type requestTagged struct {
	Path string `json:"path" validate:"acme_path"`
}

func (s *OptionsPublicTestSuite) TestOptions() {
	tests := []struct {
		name         string
		opts         []behavior.Option
		validateFunc func(def *internalbehavior.Behavior)
	}{
		{
			name: "when the behavior is internal, keeps state and has a title",
			opts: []behavior.Option{
				behavior.Internal,
				behavior.KeepsState,
				behavior.Title("Acme options"),
			},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.True(def.Internal)
				s.True(def.KeepsState)
				s.Equal("Acme options", def.Title)
			},
		},
		{
			name: "when options are one option, each holds",
			opts: []behavior.Option{behavior.Options(behavior.Node, behavior.API)},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Equal(internalbehavior.NodePlacement, def.Placement)
				s.True(def.API)
			},
		},
		{
			name: "when the behavior runs programs and joins groups",
			opts: []behavior.Option{
				behavior.Groups("systemd-journal"),
				behavior.Runs("ip", behavior.AnyProgram),
				behavior.RunsIfPresent("zfs"),
				behavior.RunsOnPlatform(behavior.PlatformDebian, "dpkg-query"),
				behavior.ReadsFiles("/etc/sysctl.conf"),
			},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Equal([]string{"systemd-journal"}, def.GroupNames)
				s.Equal([]string{"ip", internalbehavior.AnyProgram}, def.Runs)
				s.Equal([]string{"zfs"}, def.RunsIfPresent)
				s.Equal([]string{"/etc/sysctl.conf"}, def.ReadFiles)
				s.Equal([]internalbehavior.PlatformPrograms{{
					Platform: internalbehavior.PlatformDebian,
					Programs: []string{"dpkg-query"},
				}}, def.PlatformRuns)
			},
		},
		{
			name: "when the behavior relaxes the sandbox, each setting is the internal one",
			opts: []behavior.Option{behavior.Relaxes(
				behavior.ProtectKernelTunables, behavior.ProtectHome,
				behavior.ProtectKernelModules, behavior.ProtectClock,
				behavior.PrivateDevices, behavior.ProtectSystem, behavior.NoNewPrivileges,
			)},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Equal([]internalbehavior.Relax{
					internalbehavior.ProtectKernelTunables, internalbehavior.ProtectHome,
					internalbehavior.ProtectKernelModules, internalbehavior.ProtectClock,
					internalbehavior.PrivateDevices, internalbehavior.ProtectSystem,
					internalbehavior.NoNewPrivileges,
				}, def.Relaxed)
			},
		},
		{
			name: "when the behavior declares a validate tag, the spec has its schema",
			opts: []behavior.Option{behavior.Validator("acme_key",
				func(v string) bool { return v != "" },
				func(t behavior.Target) { t.Pattern(`^[a-z]+$`) },
				"is not a key")},
			validateFunc: func(_ *internalbehavior.Behavior) {
				schema, err := internalbehavior.SchemaFor(reflect.TypeFor[tagged]())
				s.Require().NoError(err)
				s.Equal(`^[a-z]+$`, schema.Properties["key"].Pattern)
			},
		},
		{
			name: "when the behavior declares a rule of a request, the spec has its schema",
			opts: []behavior.Option{behavior.RequestValidator("acme_path",
				func(v string) bool { return v == "/srv" },
				func(t behavior.Target) { t.Pattern(`^/`) },
				"is not /srv")},
			validateFunc: func(_ *internalbehavior.Behavior) {
				schema, err := internalbehavior.SchemaFor(reflect.TypeFor[requestTagged]())
				s.Require().NoError(err)
				s.Equal(`^/`, schema.Properties["path"].Pattern)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer internalbehavior.Reset()
			tc.validateFunc(defOf(tc.opts...))
		})
	}
}

func TestOptionsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(OptionsPublicTestSuite))
}
