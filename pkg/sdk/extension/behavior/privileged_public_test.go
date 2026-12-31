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
	"context"
	"errors"
	"io/fs"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
)

type PrivilegedPublicTestSuite struct {
	suite.Suite
}

type (
	stepIn struct {
		Name    string            `json:"name"`
		Mode    behavior.FileMode `json:"mode"`
		Content string            `json:"content"`
	}
	stepOut struct {
		Platform string `json:"platform"`
	}
)

// write is a privileged step of the tests: it gives the platform of its host.
func write(
	_ context.Context,
	h behavior.Host,
	_ stepIn,
) (stepOut, error) {
	return stepOut{Platform: string(h.Platform)}, nil
}

// stepOf is the internal step of s, in a behavior of its own.
func stepOf(
	s *behavior.PrivilegedStep,
) *internalbehavior.PrivilegedStep {
	return defOf(s).Steps[0]
}

func (s *PrivilegedPublicTestSuite) TestPrivileged() {
	tests := []struct {
		name         string
		step         *behavior.PrivilegedStep
		validateFunc func(st *internalbehavior.PrivilegedStep)
	}{
		{
			name: "when a step has each declaration",
			step: behavior.Privileged("write", write).
				Describe("Write the file").
				Arg("name", `[a-z]+`).Secret().
				Arg("mode", `[0-7]{4}`).
				Data("content", 64).
				Refuses("/etc/shadow").
				Writes("/etc/acme/*").
				Runs("install").
				Bus("org.freedesktop.NetworkManager").
				Needs("CAP_CHOWN").
				Relaxes(behavior.ProtectSystem).
				RootEquivalent().
				MaxRuntime(time.Minute),
			validateFunc: func(st *internalbehavior.PrivilegedStep) {
				s.Equal("write", st.Name)
				s.Equal("acme.options", st.Behavior)
				s.Equal("Write the file", st.Description)
				s.Require().Len(st.Args, 3)
				s.True(st.Args[0].Secret)
				s.Equal(`[0-7]{4}`, st.Args[1].Pattern)
				s.True(st.Args[2].Data)
				s.Equal(64, st.Args[2].Max)
				s.Equal([]string{"/etc/shadow"}, st.Refused)
				s.Equal([]string{"/etc/acme/*"}, st.WritePaths)
				s.Equal([]string{"install"}, st.RunsPrograms)
				s.Equal([]string{"org.freedesktop.NetworkManager"}, st.BusNames)
				s.Equal([]string{"CAP_CHOWN"}, st.Caps)
				s.Equal([]internalbehavior.Relax{internalbehavior.ProtectSystem}, st.Relaxed)
				s.True(st.RootEq)
				s.Equal(time.Minute, st.Runtime)
				s.False(st.ReadOnly)
			},
		},
		{
			name: "when a step writes nothing",
			step: behavior.Privileged("signal", write).WritesNothing(),
			validateFunc: func(st *internalbehavior.PrivilegedStep) {
				s.True(st.NoWrites)
				s.Empty(st.WritePaths)
			},
		},
		{
			name: "when a step reads",
			step: behavior.Privileged("read", write).Read(),
			validateFunc: func(st *internalbehavior.PrivilegedStep) {
				s.True(st.ReadOnly)
			},
		},
		{
			name: "when the agent runs the step, it gets the host of the agent",
			step: behavior.Privileged("write", write).
				Arg("name", `[a-z]+`).Arg("mode", `[0-7]{4}`).Data("content", 64),
			validateFunc: func(st *internalbehavior.PrivilegedStep) {
				out, err := st.Run(context.Background(),
					host.Host{Platform: internalbehavior.PlatformDebian},
					stepIn{Name: "a", Mode: 0o644})
				s.Require().NoError(err)
				s.Equal(stepOut{Platform: "debian"}, out)
			},
		},
		{
			name: "when a test runs the step, it gets the Host of the test",
			step: behavior.Privileged("write", write).
				Arg("name", `[a-z]+`).Arg("mode", `[0-7]{4}`).Data("content", 64),
			validateFunc: func(st *internalbehavior.PrivilegedStep) {
				out, err := st.Run(context.Background(),
					behavior.Host{Platform: behavior.PlatformSUSE},
					stepIn{Name: "a", Mode: 0o644})
				s.Require().NoError(err)
				s.Equal(stepOut{Platform: "suse"}, out)
			},
		},
		{
			name: "when the step gets a host that is not a Host, an error",
			step: behavior.Privileged("write", write).
				Arg("name", `[a-z]+`).Arg("mode", `[0-7]{4}`).Data("content", 64),
			validateFunc: func(st *internalbehavior.PrivilegedStep) {
				_, err := st.Run(context.Background(), "web-01", stepIn{Name: "a"})
				s.ErrorContains(err, "takes a Host, not a string")
			},
		},
		{
			name: "when the mode of the input does not match, the check refuses it",
			step: behavior.Privileged("write", write).
				Arg("name", `[a-z]+`).Arg("mode", `0[0-7]{3}`).Data("content", 64),
			validateFunc: func(st *internalbehavior.PrivilegedStep) {
				s.NoError(st.Check(stepIn{Name: "a", Mode: 0o644}))
				s.Error(st.Check(stepIn{Name: "a", Mode: 0o4755}))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			internalbehavior.Reset()
			defer internalbehavior.Reset()
			tc.validateFunc(stepOf(tc.step))
		})
	}
}

func (s *PrivilegedPublicTestSuite) TestEscalate() {
	tests := []struct {
		name         string
		escalator    func(ctrl *gomock.Controller) behavior.Escalator
		validateFunc func(out stepOut, err error)
	}{
		{
			name: "when the host runs the step, the output is decoded",
			escalator: func(ctrl *gomock.Controller) behavior.Escalator {
				m := mocks.NewMockEscalator(ctrl)
				m.EXPECT().Escalate(gomock.Any(), "acme.hello", "write", stepIn{Name: "a"}).
					Return([]byte(`{"platform":"linux"}`), nil)

				return m
			},
			validateFunc: func(out stepOut, err error) {
				s.Require().NoError(err)
				s.Equal(stepOut{Platform: "linux"}, out)
			},
		},
		{
			name: "when the host has no escalator, ErrNoEscalator",
			escalator: func(*gomock.Controller) behavior.Escalator {
				return nil
			},
			validateFunc: func(_ stepOut, err error) {
				s.ErrorIs(err, behavior.ErrNoEscalator)
			},
		},
		{
			name: "when the step fails, its error",
			escalator: func(ctrl *gomock.Controller) behavior.Escalator {
				m := mocks.NewMockEscalator(ctrl)
				m.EXPECT().Escalate(gomock.Any(), "acme.hello", "write", stepIn{Name: "a"}).
					Return(nil, errors.New("refused"))

				return m
			},
			validateFunc: func(_ stepOut, err error) {
				s.ErrorContains(err, "refused")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			h := behavior.Host{Escalator: tc.escalator(ctrl)}
			tc.validateFunc(behavior.Escalate[stepOut](context.Background(), h,
				"acme.hello", "write", stepIn{Name: "a"}))
		})
	}
}

func (s *PrivilegedPublicTestSuite) TestRoot() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a method runs a step, its arguments are those of the agent",
			validateFunc: func() {
				s.Equal(internalbehavior.PrivilegedArgs("acme.hello", "write"),
					behavior.PrivilegedArgs("acme.hello", "write"))
			},
		},
		{
			name: "when a mode is text, it is octal with four digits",
			validateFunc: func() {
				s.Equal("0644", behavior.FileMode(0o644).String())
				s.Equal("2750", behavior.OctalMode(fs.ModeSetgid|0o750))
			},
		},
		{
			name: "when an extension changes the account lists, the lists of the agent stay",
			validateFunc: func() {
				caps, files := behavior.AccountCaps(), behavior.AccountFiles()
				caps[0], files[0] = "CAP_SYS_ADMIN", "/etc/sudoers"
				s.NotContains(internalbehavior.AccountCaps, "CAP_SYS_ADMIN")
				s.NotContains(internalbehavior.AccountFiles, "/etc/sudoers")
				s.Equal(internalbehavior.AccountCaps, behavior.AccountCaps())
			},
		},
		{
			name: "when a path or a group gives root, it is the list of the agent",
			validateFunc: func() {
				s.True(behavior.RootOnly("/etc/shadow"))
				s.False(behavior.RootOnly("/etc/hostname"))
				s.Equal(internalbehavior.RootGroups(), behavior.RootGroups())
				s.True(behavior.RootGroup(behavior.RootGroups()[0]))
				s.False(behavior.RootGroup("users"))
				s.Equal(internalbehavior.AccountCaps, behavior.AccountCaps())
				s.Equal(internalbehavior.AccountFiles, behavior.AccountFiles())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestPrivilegedPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PrivilegedPublicTestSuite))
}
