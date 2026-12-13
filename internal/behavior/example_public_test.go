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
	"fmt"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

type ExamplePublicTestSuite struct {
	suite.Suite
}

func (s *ExamplePublicTestSuite) TestExample() {
	tests := []struct {
		name string
		m    *behavior.Method
		want []behavior.Example
	}{
		{
			name: "each example keeps its input, output, givens and effects, in order",
			m: behavior.Write("create", set).
				Example("One", getIn{Key: "a"}, result{Key: "a"},
					behavior.After(getIn{Key: "b"}),
					behavior.Wrote("/etc/a", "a = 1\n"),
				).
				Example("Two", getIn{Key: "c"}, result{Key: "c"}),
			want: []behavior.Example{
				{
					Doc: "One", Input: getIn{Key: "a"}, Output: result{Key: "a"},
					Given: []behavior.Given{{Kind: behavior.GivenCall, Input: getIn{Key: "b"}}},
					Effects: []behavior.Effect{
						{Kind: behavior.EffectWrote, Path: "/etc/a", Content: "a = 1\n"},
					},
				},
				{Doc: "Two", Input: getIn{Key: "c"}, Output: result{Key: "c"}},
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.m.Examples)
		})
	}
}

func (s *ExamplePublicTestSuite) TestFails() {
	tests := []struct {
		name string
		m    *behavior.Method
		want []behavior.Refusal
	}{
		{
			name: "a refusal keeps its input, its givens and its error",
			m: behavior.Read("get", get).
				Fails("An unmanaged key", getIn{Key: "a"}, "not managed", behavior.After(getIn{Key: "b"})),
			want: []behavior.Refusal{{
				Example: behavior.Example{
					Doc:   "An unmanaged key",
					Input: getIn{Key: "a"},
					Given: []behavior.Given{{Kind: behavior.GivenCall, Input: getIn{Key: "b"}}},
				},
				Error: "not managed",
			}},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.m.Refusals)
		})
	}
}

func (s *ExamplePublicTestSuite) TestRunsOn() {
	limited := behavior.Example{Platforms: []behavior.PlatformName{behavior.PlatformSUSE}}
	tests := []struct {
		name     string
		ex       behavior.Example
		platform behavior.PlatformName
		want     bool
	}{
		{name: "an example with no platforms runs on each", platform: "debian", want: true},
		{
			name:     "an example runs on a platform that it names",
			ex:       limited,
			platform: behavior.PlatformSUSE,
			want:     true,
		},
		{name: "an example does not run on another platform", ex: limited, platform: "debian"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.ex.RunsOn(tc.platform))
		})
	}
}

func (s *ExamplePublicTestSuite) TestHostOptions() {
	tests := []struct {
		name   string
		option behavior.HostOption
		want   behavior.Example
	}{
		{
			name:   "when After names a call",
			option: behavior.After(getIn{Key: "b"}),
			want: behavior.Example{
				Given: []behavior.Given{{Kind: behavior.GivenCall, Input: getIn{Key: "b"}}},
			},
		},
		{
			name:   "when OnPlatform limits the example to platforms",
			option: behavior.OnPlatform(behavior.PlatformSUSE, "debian"),
			want: behavior.Example{
				Platforms: []behavior.PlatformName{behavior.PlatformSUSE, "debian"},
			},
		},
		{
			name:   "when NotLive keeps the example off a live host",
			option: behavior.NotLive("no method starts a process"),
			want:   behavior.Example{NotLive: "no method starts a process"},
		},
		{
			name:   "when Live gives a field the live target's fact",
			option: behavior.Live("name", behavior.FactInterface),
			want: behavior.Example{
				Live: []behavior.LiveField{{Field: "name", Fact: behavior.FactInterface}},
			},
		},
		{
			name:   "when Links gives a symbolic link",
			option: behavior.Links("/etc/localtime", "/usr/share/zoneinfo/UTC"),
			want: behavior.Example{Given: []behavior.Given{
				{
					Kind:    behavior.GivenLink,
					Path:    "/etc/localtime",
					Content: "/usr/share/zoneinfo/UTC",
				},
			}},
		},
		{
			name:   "when Prints gives a command's output",
			option: behavior.Prints("sysctl -n a", "1"),
			want: behavior.Example{Given: []behavior.Given{
				{Kind: behavior.GivenOutput, Command: "sysctl -n a", Content: "1"},
			}},
		},
		{
			name:   "when Exits gives a command's exit code",
			option: behavior.Exits("false", 1),
			want: behavior.Example{Given: []behavior.Given{
				{Kind: behavior.GivenOutput, Command: "false", ExitCode: 1},
			}},
		},
		{
			name:   "when ExistsAfter gives a file's content once a command has run",
			option: behavior.ExistsAfter("groupadd -- dev", "/etc/group", "dev:x:1:\n"),
			want: behavior.Example{Given: []behavior.Given{
				{
					Kind:    behavior.GivenFile,
					Path:    "/etc/group",
					Content: "dev:x:1:\n",
					After:   "groupadd -- dev",
				},
			}},
		},
		{
			name:   "when PrintsAfter gives a command's output once another has run",
			option: behavior.PrintsAfter("apt-get install tree", "dpkg-query -W tree", "installed"),
			want: behavior.Example{Given: []behavior.Given{
				{
					Kind:    behavior.GivenOutput,
					Command: "dpkg-query -W tree",
					Content: "installed",
					After:   "apt-get install tree",
				},
			}},
		},
		{
			name:   "when Exists puts a file there first",
			option: behavior.Exists("/etc/a", "x"),
			want: behavior.Example{Given: []behavior.Given{
				{Kind: behavior.GivenFile, Path: "/etc/a", Content: "x"},
			}},
		},
		{
			name:   "when Stored puts an object in the object store first",
			option: behavior.Stored("app.conf", "x", "template"),
			want: behavior.Example{Given: []behavior.Given{
				{
					Kind:        behavior.GivenObject,
					Path:        "app.conf",
					Content:     "x",
					ContentType: "template",
				},
			}},
		},
		{
			name:   "when Wrote says a file's content after",
			option: behavior.Wrote("/etc/a", "a = 1\n"),
			want: behavior.Example{Effects: []behavior.Effect{
				{Kind: behavior.EffectWrote, Path: "/etc/a", Content: "a = 1\n"},
			}},
		},
		{
			name:   "when Removed says a file is gone",
			option: behavior.Removed("/etc/b"),
			want: behavior.Example{
				Effects: []behavior.Effect{{Kind: behavior.EffectRemoved, Path: "/etc/b"}},
			},
		},
		{
			name:   "when MadeDir says a directory and its mode",
			option: behavior.MadeDir("/etc/c", "2750"),
			want: behavior.Example{Effects: []behavior.Effect{
				{Kind: behavior.EffectDir, Path: "/etc/c", Content: "2750"},
			}},
		},
		{
			name:   "when Ran names a command line",
			option: behavior.Ran("sysctl", "-p", "/etc/a"),
			want: behavior.Example{Effects: []behavior.Effect{
				{Kind: behavior.EffectRan, Command: "sysctl -p /etc/a"},
			}},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := behavior.Read("get", get).Example("", nil, nil, tc.option)

			s.Equal(tc.want, m.Examples[0])
		})
	}
}

func (s *ExamplePublicTestSuite) TestOctalMode() {
	tests := []struct {
		name string
		mode fs.FileMode
		want string
	}{
		{name: "when the mode has only permission bits", mode: fs.ModeDir | 0o755, want: "0755"},
		{
			name: "when the mode has the setgid bit",
			mode: fs.ModeDir | fs.ModeSetgid | 0o770,
			want: "2770",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.OctalMode(tc.mode))
		})
	}
}

func TestExamplePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ExamplePublicTestSuite))
}

// MotdProvider is what each platform implements for the example behavior.
type MotdProvider interface {
	Read(ctx context.Context) (string, error)
	Write(ctx context.Context, text string) (bool, error)
}

// MotdGetInput is get's input; it has no fields.
type MotdGetInput struct{}

// MotdUpdateInput is update's input.
type MotdUpdateInput struct {
	Text string `json:"text" validate:"required,max=1024" doc:"The message to show at login"`
}

// Motd is get's output.
type Motd struct {
	Text string `json:"text" doc:"The message shown at login"`
}

// MotdResult is update's output. A write reports whether it changed the host.
type MotdResult struct {
	Changed bool `json:"changed" doc:"Whether the message changed"`
}

// MotdUserInput addresses one user's message.
type MotdUserInput struct {
	User string `json:"user" validate:"required" doc:"The user whose message to read"`
}

// MotdSettings are the behavior's standing agent config.
type MotdSettings struct {
	Path string `mapstructure:"path" doc:"File the message is written to" validate:"required,startswith=/"`
}

func getMotd(
	ctx context.Context,
	p MotdProvider,
	_ MotdGetInput,
) (Motd, error) {
	text, err := p.Read(ctx)

	return Motd{Text: text}, err
}

func getUserMotd(
	ctx context.Context,
	p MotdProvider,
	_ MotdUserInput,
) (Motd, error) {
	text, err := p.Read(ctx)

	return Motd{Text: text}, err
}

func updateMotd(
	ctx context.Context,
	p MotdProvider,
	in MotdUpdateInput,
) (MotdResult, error) {
	changed, err := p.Write(ctx, in.Text)

	return MotdResult{Changed: changed}, err
}

// A behavior is a definition. Everything served for it is derived from the
// definition: the route, the command and the permission of each method.
func Example() {
	motd := behavior.Define("motd", "The message shown at login",
		behavior.Node,
		behavior.API, behavior.Area("config"),
		behavior.CLI,
		behavior.Read("get", getMotd).
			Describe("Get the message of the day"),
		behavior.Write("update", updateMotd).
			Describe("Set the message of the day").
			Explain("Writes the file and reports changed: false when it already holds the text."),
	)

	for _, m := range motd.Methods {
		fmt.Println(m.HTTPMethod(), motd.Path(m), motd.Permission(m.PermissionVerb()))
		fmt.Println("  ", motd.Command(m))
	}

	// Output:
	// GET /api/node/{hostname}/motd motd:read
	//    osapi client node motd get
	// PUT /api/node/{hostname}/motd motd:write
	//    osapi client node motd update
}

// Under puts a behavior under the collection of a parent, with no key of
// the parent. Its permission is the parent's.
func ExampleUnder() {
	log := behavior.Define("log", "The entries of the journal",
		behavior.Node,
		behavior.Read("list", getMotd).Describe("List the entries"),
	)
	source := behavior.Define("source", "The sources of the journal",
		behavior.Node,
		behavior.Under(log),
		behavior.Read("list", getMotd).Describe("List the sources"),
	)

	m := source.Methods[0]
	fmt.Println(source.Path(m), source.Permission(m.PermissionVerb()))

	// Output:
	// /api/node/{hostname}/log/source log:read
}

// Key puts an input field in the path, for a method that addresses one item.
func ExampleMethod_Key() {
	b := behavior.Define("motd", "The message shown at login",
		behavior.Node,
		behavior.Read("get", getUserMotd).Key("user").Describe("Get one user's message"),
	)

	m := b.Methods[0]
	fmt.Println(m.HTTPMethod(), b.Path(m))

	// Output:
	// GET /api/node/{hostname}/motd/{user}
}

// Config declares settings. Their keys sit under behaviors.<name>, each with
// an agent start flag, and a method reads the decoded struct with Settings.
func ExampleConfig() {
	b := behavior.Define("motd", "The message shown at login",
		behavior.Node,
		behavior.Config(MotdSettings{Path: "/etc/motd"}),
		behavior.Read("get", getMotd).Describe("Get the message of the day"),
	)

	fmt.Println(b.SettingsKey())
	fmt.Println("--" + b.SettingFlag("path"))

	// At startup the agent decodes the config and hands it over; a method
	// then reads it.
	b.SetSettings(MotdSettings{Path: "/etc/motd"})
	fmt.Println(behavior.Settings[MotdSettings](b).Path)

	// Output:
	// behaviors.motd
	// --motd-path
	// /etc/motd
}

// motdFile is the example's Linux provider: it keeps the message in a file.
type motdFile struct {
	path string
	text string
}

func (f *motdFile) Read(context.Context) (string, error) { return f.text, nil }

func (f *motdFile) Write(_ context.Context, text string) (bool, error) {
	changed := f.text != text
	f.text = text

	return changed, nil
}

// Platform declares how the provider is built on each platform. The agent
// builds the one for its own platform at startup, with its settings; on any
// other platform the behavior's methods are skipped.
func ExamplePlatform() {
	motd := behavior.Define("motd", "The message shown at login",
		behavior.Node,
		behavior.Config(MotdSettings{Path: "/etc/motd"}),
		behavior.Platform("debian", func(h host.Host) (MotdProvider, error) {
			return &motdFile{path: host.Settings[MotdSettings](h).Path}, nil
		}),
		behavior.Root("tee", "/etc/motd").RootEquivalent(),
		behavior.Read("get", getMotd).Describe("Get the message of the day"),
	)
	motd.SetSettings(MotdSettings{Path: "/etc/motd"})

	// The agent puts the behavior's settings in the host it passes.
	h := host.Host{Settings: motd.CurrentSettings()}

	//nolint:errcheck // debian has a provider of motd
	p, _ := motd.Provider("debian", h)
	fmt.Println(p.(*motdFile).path)

	//nolint:errcheck // fedora has no provider, which the example prints
	p, _ = motd.Provider("fedora", h)
	fmt.Println(p == nil)

	// Output:
	// /etc/motd
	// true
}

// ValidateBehavior reports what a definition gets wrong, as osapi dsl behavior
// validate does for every registered one.
func ExampleValidateBehavior() {
	b := behavior.Define("motd", "The message shown at login",
		behavior.Node,
		behavior.Read("get", getMotd),
	)

	for _, p := range behavior.ValidateBehavior(b) {
		fmt.Println(p.Rule)
	}

	// Output:
	// platform
	// doc
}
