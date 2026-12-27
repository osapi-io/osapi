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
	"testing"

	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MethodPublicTestSuite struct {
	suite.Suite
}

type setIn struct {
	Name string `json:"name"`
}

type setOut struct {
	Changed bool `json:"changed"`
}

func set(
	_ context.Context,
	_ *greeter,
	_ setIn,
) (setOut, error) {
	return setOut{}, nil
}

// methodOf is the internal method of m, in a behavior of its own.
func methodOf(
	m *behavior.Method,
) *internalbehavior.Method {
	internalbehavior.Reset()
	defer internalbehavior.Reset()
	b := behavior.Register(behavior.Define("acme.method", "x", m))

	return internalbehavior.Lookup(b.Name()).Methods[0]
}

func (s *MethodPublicTestSuite) TestMethod() {
	tests := []struct {
		name         string
		method       *behavior.Method
		validateFunc func(m *internalbehavior.Method)
	}{
		{
			name: "when a read has its docs",
			method: behavior.Read("get", greet).
				Describe("Get the greeting").
				Explain("Reads the greeting."),
			validateFunc: func(m *internalbehavior.Method) {
				s.Equal("get", m.Name)
				s.Equal("Get the greeting", m.Doc)
				s.Equal("Reads the greeting.", m.Long)
				s.False(m.Admin)
			},
		},
		{
			name: "when a write is for the admin role and runs programs",
			method: behavior.Write("update", set).
				AdminOnly().
				Runs("timedatectl"),
			validateFunc: func(m *internalbehavior.Method) {
				s.Equal("update", m.Name)
				s.True(m.Admin)
				s.Equal([]string{"timedatectl"}, m.RunsPrograms)
			},
		},
		{
			name: "when a write runs a program as root, each argument keeps its shape",
			method: behavior.Write("update", set).Root("timedatectl",
				"set-timezone",
				behavior.OneOf("UTC", "Etc/UTC"),
				behavior.Arg(behavior.Lit("Etc/"), behavior.Class("[A-Z]", 1, 3)),
			),
			validateFunc: func(m *internalbehavior.Method) {
				s.Require().Len(m.RootCalls, 1)
				s.Equal("timedatectl", m.RootCalls[0].Program)
				s.Equal([]internalbehavior.RootArg{
					internalbehavior.Arg(internalbehavior.Lit("set-timezone")),
					internalbehavior.Arg(internalbehavior.OneOf("UTC", "Etc/UTC")),
					internalbehavior.Arg(
						internalbehavior.Lit("Etc/"),
						internalbehavior.Class("[A-Z]", 1, 3),
					),
				}, m.RootCalls[0].Args)
			},
		},
		{
			name:   "when an argument as root is not a string, a Segment or an Arg",
			method: behavior.Write("update", set).Root("timedatectl", 1),
			validateFunc: func(m *internalbehavior.Method) {
				s.Require().Len(m.RootCalls, 1)
				s.Empty(m.RootCalls[0].Args)
			},
		},
		{
			name: "when a method has an example and a refusal",
			method: behavior.Write("update", set).
				Example("A new name", setIn{Name: "a"}, setOut{Changed: true},
					behavior.Wrote("/etc/acme/hello", "a"),
				).
				Fails("No name", setIn{}, "required", behavior.Exists("/etc/acme/hello", "b")),
			validateFunc: func(m *internalbehavior.Method) {
				s.Require().Len(m.Examples, 1)
				s.Equal("A new name", m.Examples[0].Doc)
				s.Equal(setIn{Name: "a"}, m.Examples[0].Input)
				s.Equal(setOut{Changed: true}, m.Examples[0].Output)
				s.Len(m.Examples[0].Effects, 1)
				s.Require().Len(m.Refusals, 1)
				s.Equal("required", m.Refusals[0].Error)
				s.Len(m.Refusals[0].Given, 1)
			},
		},
		{
			name: "when an example gives the host files, a link and an earlier call",
			method: behavior.Write("update", set).Example("x", setIn{}, setOut{},
				behavior.Exists("/etc/timezone", "UTC\n"),
				behavior.ExistsAfter("timedatectl set-timezone UTC", "/etc/timezone", "UTC\n"),
				behavior.Links("/etc/localtime", "../usr/share/zoneinfo/Etc/UTC"),
				behavior.After(setIn{Name: "a"}),
			),
			validateFunc: func(m *internalbehavior.Method) {
				s.Require().Len(m.Examples, 1)
				s.Equal([]internalbehavior.Given{
					internalbehavior.Exists("/etc/timezone", "UTC\n"),
					internalbehavior.ExistsAfter(
						"timedatectl set-timezone UTC",
						"/etc/timezone",
						"UTC\n",
					),
					internalbehavior.Links("/etc/localtime", "../usr/share/zoneinfo/Etc/UTC"),
					internalbehavior.After(setIn{Name: "a"}),
				}, m.Examples[0].Given)
			},
		},
		{
			name: "when an example writes a file, runs a program and reads it back",
			method: behavior.Write("update", set).Example("x", setIn{}, setOut{},
				behavior.Wrote("/etc/acme/hello", "a"),
				behavior.Ran("timedatectl", "set-timezone", "UTC"),
				behavior.Reads(greetIn{}, greetOut{Text: "a"}, "text"),
			),
			validateFunc: func(m *internalbehavior.Method) {
				s.Require().Len(m.Examples, 1)
				s.Equal([]internalbehavior.Effect{
					internalbehavior.Wrote("/etc/acme/hello", "a"),
					internalbehavior.Ran("timedatectl", "set-timezone", "UTC"),
				}, m.Examples[0].Effects)
				s.Equal([]internalbehavior.ReadBack{
					{Input: greetIn{}, Want: greetOut{Text: "a"}, Fields: []string{"text"}},
				}, m.Examples[0].ReadBacks)
			},
		},
		{
			name:   "when a write is an action, it is the action of the internal DSL",
			method: behavior.Action("restart", set).Always().Disrupts("it restarts the host"),
			validateFunc: func(m *internalbehavior.Method) {
				s.True(m.Action)
				s.True(m.AlwaysChanges)
				s.True(m.Disruptive)
				s.Equal("it restarts the host", m.Disruption)
			},
		},
		{
			name: "when a method has a key, a match and platforms",
			method: behavior.Read("list", greet).
				Key("name").
				Match("key").
				On(behavior.PlatformDebian).
				NotAFact("the index is what the repositories have"),
			validateFunc: func(m *internalbehavior.Method) {
				s.Equal("name", m.KeyField)
				s.Equal("key", m.MatchOn)
				s.Equal(
					[]internalbehavior.PlatformName{internalbehavior.PlatformDebian},
					m.Platforms,
				)
				s.Equal("the index is what the repositories have", m.NonFact)
			},
		},
		{
			name: "when an action has its own permission and reads nothing back",
			method: behavior.Action("exec", set).
				PermitAs(types.VerbExec).
				ReadsNothing("its output is its result"),
			validateFunc: func(m *internalbehavior.Method) {
				s.Equal(types.VerbExec, m.PermitVerb)
				s.Equal("its output is its result", m.NoReadBack)
			},
		},
		{
			name:   "when an action runs a shell command line",
			method: behavior.Action("shell", set).Shell(),
			validateFunc: func(m *internalbehavior.Method) {
				s.Equal(types.VerbShell, m.PermitVerb)
			},
		},
		{
			name: "when a method has a step on the controller",
			method: behavior.Write("update", set).Before(
				func(_ context.Context, in setIn) (setIn, error) { return in, nil },
			),
			validateFunc: func(m *internalbehavior.Method) {
				s.True(m.HasBefore())
			},
		},
		{
			name: "when an example gives the host programs and objects",
			method: behavior.Write("update", set).Example("x", setIn{}, setOut{},
				behavior.Prints("hostname", "web-01\n"),
				behavior.PrintsAfter("hostnamectl set-hostname web-02", "hostname", "web-02\n"),
				behavior.Exits("systemctl is-active acme", 3),
				behavior.Stored("motd", "hello", types.ContentRaw),
				behavior.MadeDir("/etc/acme", "2750"),
				behavior.Removed("/etc/acme/old"),
			),
			validateFunc: func(m *internalbehavior.Method) {
				s.Require().Len(m.Examples, 1)
				s.Equal([]internalbehavior.Given{
					internalbehavior.Prints("hostname", "web-01\n"),
					internalbehavior.PrintsAfter(
						"hostnamectl set-hostname web-02",
						"hostname",
						"web-02\n",
					),
					internalbehavior.Exits("systemctl is-active acme", 3),
					internalbehavior.Stored("motd", "hello", types.ContentRaw),
				}, m.Examples[0].Given)
				s.Equal([]internalbehavior.Effect{
					internalbehavior.MadeDir("/etc/acme", "2750"),
					internalbehavior.Removed("/etc/acme/old"),
				}, m.Examples[0].Effects)
			},
		},
		{
			name: "when an example is for the fake host or some platforms only",
			method: behavior.Write("update", set).Example("x", setIn{}, setOut{},
				behavior.NotLive("no real host has it"),
				behavior.NoReadBack("its output is its result"),
				behavior.OnPlatform(behavior.PlatformSUSE),
				behavior.ReadsNone(greetIn{}, greetOut{Text: "a"}, "text"),
			),
			validateFunc: func(m *internalbehavior.Method) {
				s.Require().Len(m.Examples, 1)
				e := m.Examples[0]
				s.Equal("no real host has it", e.NotLive)
				s.Equal("its output is its result", e.NoReadBack)
				s.Equal([]internalbehavior.PlatformName{internalbehavior.PlatformSUSE}, e.Platforms)
				s.Equal([]internalbehavior.ReadBack{
					{
						Input:  greetIn{},
						Want:   greetOut{Text: "a"},
						Fields: []string{"text"},
						None:   true,
					},
				}, e.ReadBacks)
			},
		},
		{
			name: "when an example takes facts of the live host, each is the internal fact",
			method: behavior.Write("update", set).Example("x", setIn{}, setOut{},
				behavior.Live("interface", behavior.FactInterface),
				behavior.Live("group", behavior.FactAdminGroup),
				behavior.Live("user", behavior.FactUser),
				behavior.Live("pid", behavior.FactPID),
				behavior.Live("service", behavior.FactSSHService),
				behavior.Live("unit", behavior.FactSSHUnit),
			),
			validateFunc: func(m *internalbehavior.Method) {
				s.Require().Len(m.Examples, 1)
				s.Equal([]internalbehavior.LiveField{
					{Field: "interface", Fact: internalbehavior.FactInterface},
					{Field: "group", Fact: internalbehavior.FactAdminGroup},
					{Field: "user", Fact: internalbehavior.FactUser},
					{Field: "pid", Fact: internalbehavior.FactPID},
					{Field: "service", Fact: internalbehavior.FactSSHService},
					{Field: "unit", Fact: internalbehavior.FactSSHUnit},
				}, m.Examples[0].Live)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(methodOf(tc.method))
		})
	}
}

func TestMethodPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodPublicTestSuite))
}
