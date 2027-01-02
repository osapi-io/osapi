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
package cmd

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/apicontract"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/sdk/sdkspec"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/skills"
	"github.com/osapi-io/osapi/internal/skills/eval"
	sdkclient "github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type RootTestSuite struct {
	suite.Suite

	// args are the arguments of the process, and config its config, which a
	// subtest restores.
	args   []string
	config config.Config
}

func TestRootTestSuite(t *testing.T) {
	suite.Run(t, new(RootTestSuite))
}

// TestPatterns: each expression that a package of osapi keeps in a
// pattern.New variable compiles. cmd links each package, so its variables are
// set.
func (s *RootTestSuite) TestPatterns() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "each pattern of each package compiles",
			validateFunc: func() {
				s.NoError(pattern.Errors())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *RootTestSuite) SetupSubTest() {
	s.args, s.config = os.Args, appConfig
}

func (s *RootTestSuite) TearDownSubTest() {
	os.Args, appConfig = s.args, s.config
	// viper as it is before initConfig: no file of -f, and no key of it.
	viper.Set("osapiFile", nil)
	viper.SetConfigType("yaml")
	s.NoError(viper.ReadConfig(strings.NewReader("")))
}

// TestSkipConfig: a command that reads no config is matched by its path,
// so osapi client agent config, a command of the API, reads the config and
// osapi config does not.
func (s *RootTestSuite) TestSkipConfig() {
	// skips checks skipConfig for the command of args.
	skips := func(args string, want bool) func() {
		return func() {
			os.Args = append([]string{"osapi"}, strings.Fields(args)...)
			s.Equal(want, skipConfig())
		}
	}

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name:         "when the command is version it skips the config",
			validateFunc: skips("version", true),
		},
		{
			name:         "when the command is config list it skips the config",
			validateFunc: skips("config list", true),
		},
		{
			name:         "when the command is controller role list it skips the config",
			validateFunc: skips("controller role list", true),
		},
		{
			name:         "when the command is extension spec get it skips the config",
			validateFunc: skips("extension spec get", true),
		},
		{
			name:         "when the command is client agent config update it reads the config",
			validateFunc: skips("client agent config update", false),
		},
		{
			name:         "when the command is client agent list it reads the config",
			validateFunc: skips("client agent list", false),
		},
		{
			name:         "when the command is dsl behavior verify it reads the config",
			validateFunc: skips("dsl behavior verify --name sysctl", false),
		},
		{
			name:         "when the command is dsl behavior get it skips the config",
			validateFunc: skips("dsl behavior get --name sysctl", true),
		},
		{
			name:         "when the command is controller join token create it reads the config",
			validateFunc: skips("controller join token create", false),
		},
		{
			name:         "when the command is agent collector list it skips the config",
			validateFunc: skips("agent collector list", true),
		},
		{
			name:         "when the command is dsl behavior list it skips the config",
			validateFunc: skips("dsl behavior list", true),
		},
		{
			// A bare name matches nothing. Cobra adds help and completion
			// when the tree runs.
			name: "when a command skips the config its key is the path of a command",
			validateFunc: func() {
				rootCmd.InitDefaultHelpCmd()
				rootCmd.InitDefaultCompletionCmd()
				for path := range skipConfigCmds {
					c, _, err := rootCmd.Find(strings.Fields(path)[1:])
					if err != nil || c.CommandPath() != path {
						s.Failf(
							"not a command",
							"skipConfigCmds[%q] is not the path of a command",
							path,
						)
					}
				}
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc()
		})
	}
}

// TestInitConfig: cluster apply runs before the config file exists, and
// reads one that does. Each other command refuses a file that -f names and
// that is not there.
func (s *RootTestSuite) TestInitConfig() {
	tests := []struct {
		name string
		args string
		// body is the config file, "" for none.
		body         string
		validateFunc func(err error)
	}{
		{
			name: "when the command is cluster apply and the file is not there, it runs on the defaults",
			args: "cluster apply",
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal(8080, appConfig.Controller.API.Port)
				s.False(appConfig.Telemetry.Tracing.Enabled)
			},
		},
		{
			name: "when the command is cluster apply and the file is there, it reads the tracing",
			args: "cluster apply",
			body: "telemetry: {tracing: {enabled: true, exporter: otlp, otlp_endpoint: \"hub.example.com:4317\"}}\n",
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal("hub.example.com:4317", appConfig.Telemetry.Tracing.OTLPEndpoint)
			},
		},
		{
			name: "when the command is cluster reset and the file is not there, it is an error",
			args: "cluster reset",
			validateFunc: func(err error) {
				s.ErrorIs(err, os.ErrNotExist)
			},
		},
		{
			name: "when the command is client agent list and the file is not there, it is an error",
			args: "client agent list",
			validateFunc: func(err error) {
				s.ErrorIs(err, os.ErrNotExist)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			path := filepath.Join(s.T().TempDir(), "osapi.yaml")
			if tc.body != "" {
				s.Require().NoError(os.WriteFile(path, []byte(tc.body), 0o600))
			}
			viper.Set("osapiFile", path)
			os.Args = append([]string{"osapi", "-f", path}, strings.Fields(tc.args)...)

			tc.validateFunc(initConfig())
		})
	}
}

// describers are the groups of a part of osapi-io that describes itself:
// each DSL, the Go SDK, gohai's collectors and the extensions of the binary.
// CONTRIBUTING.md of the specs says each has the same four commands.
var describers = []string{
	"dsl behavior", "dsl endpoint", "dsl command", "dsl chain", "sdk", "agent collector", "config",
	"extension",
}

// TestFourCommands: each group that describes a part of osapi-io has list,
// get, spec get and validate, each with --json, so a person or an agent
// reads each part the same way.
func (s *RootTestSuite) TestFourCommands() {
	for _, g := range describers {
		for _, sub := range []string{"list", "get", "spec get", "validate"} {
			path := strings.Fields(g + " " + sub)
			c, rest, err := rootCmd.Find(path)
			s.Require().NoError(err, "osapi %s", strings.Join(path, " "))
			s.Empty(rest)
			s.Equal(path[len(path)-1], c.Name(), "osapi %s is a command", strings.Join(path, " "))
			s.NotNil(c.Flag("json"), "osapi %s has --json", strings.Join(path, " "))
		}
	}
}

// TestEveryCommand: the help of every command is held to one style, whether
// a person wrote it or a definition made it: the one line and each flag's
// help start with a capital letter and have no period at the end, as
// cobra's own lines have none. The long help is sentences.
func (s *RootTestSuite) TestEveryCommand() {
	// The root is a closed list: each word under it is one of
	// command.RootGroups, with its purpose as its help. help and completion
	// are cobra's own.
	for _, c := range rootCmd.Commands() {
		if c.Name() == "help" || c.Name() == "completion" {
			continue
		}
		r, ok := command.Root(c.Name())
		s.Truef(ok, "osapi %s: %q is not a word of command.RootGroups", c.Name(), c.Name())
		s.Equalf(
			r.Purpose,
			c.Short,
			"osapi %s: the help is the purpose in command.RootGroups",
			c.Name(),
		)
	}

	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		path := c.CommandPath()
		if c.Name() == "help" || c.Name() == "completion" || c.Hidden {
			return
		}
		s.styled(path, "short help", c.Short)
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Name != "help" && !f.Hidden {
				s.styled(path+" --"+f.Name, "flag help", f.Usage)
			}
		})
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(rootCmd)
}

// recordRelease rewrites the golden facts of the commands at a release. Run
// it on the commit of the release, with its version:
//
//	go test ./cmd -run TestRootTestSuite/TestCommandsKeepTheRelease -release v0.5.0
var recordRelease = flag.String(
	"release",
	"",
	"rewrite the golden facts of the commands at this release",
)

// TestCommandsKeepTheRelease holds the command tree to the facts of the last
// release. Each command, alias and flag of the release stays, until the
// release marks it Deprecated with the release that removes it, the next
// minor release (ADR 0082).
func (s *RootTestSuite) TestCommandsKeepTheRelease() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the command tree keeps each fact of the last release",
			validateFunc: func() {
				golden := filepath.Join(
					"..",
					"internal",
					"apicontract",
					"testdata",
					"release-commands.golden",
				)
				current := apicontract.Commands(rootCmd)
				if *recordRelease != "" {
					s.Require().NoError(
						os.WriteFile(golden, apicontract.FormatRelease(*recordRelease, current), 0o644),
					)
				}
				data, err := os.ReadFile(golden)
				s.Require().NoError(err)
				version, facts := apicontract.ParseRelease(data)
				s.Require().NotEmpty(facts)
				broken, err := apicontract.Broken(facts, version, current)
				s.Require().NoError(err)
				s.Empty(broken)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestCommandShape holds each command under osapi client, and each command
// of a local group, to <resource> <verb>, with the verbs and actions of the
// command layer, each word of the root to command.RootGroups, and each flag's help to its own words: a required flag is
// marked by MarkFlagRequired, which --help shows, not by its text.
func (s *RootTestSuite) TestCommandShape() {
	client, _, err := rootCmd.Find([]string{"client"})
	s.Require().NoError(err)
	roots := make([]*cobra.Command, 0, 1+len(command.All()))
	roots = append(roots, client)
	s.Require().NotEmpty(command.All())
	for _, g := range command.All() {
		// A flat group adds no word: each of its commands is under its
		// parent, so each is a root of the walk.
		if g.Flat {
			for _, m := range g.Methods {
				c, _, err := rootCmd.Find(append(g.CommandPath(), m.Name))
				s.Require().NoError(err)
				roots = append(roots, c)
			}

			continue
		}
		c, _, err := rootCmd.Find(g.CommandPath())
		s.Require().NoError(err)
		roots = append(roots, c)
	}

	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Name() == "help" || c.Hidden {
			return
		}
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			s.NotContainsf(
				f.Usage,
				"(required",
				"%s --%s: say that a flag is required with MarkFlagRequired",
				c.CommandPath(),
				f.Name,
			)
		})
		if len(c.Commands()) == 0 && c.Runnable() && c.Parent() == rootCmd {
			r, _ := command.Root(c.Name())
			s.Truef(r.Leaf,
				"%s: %q is not a leaf of command.RootGroups, for a command of the root",
				c.CommandPath(), c.Name())
		} else if len(c.Commands()) == 0 && c.Runnable() {
			s.Truef(command.Verbs[c.Name()] || command.Actions[c.Name()],
				"%s: %q is not a verb; a command is <resource> <verb>, such as agent facts list",
				c.CommandPath(), c.Name())
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	for _, r := range roots {
		walk(r)
	}
}

// styled fails on text that is empty, starts with a small letter, or ends
// with a period.
func (s *RootTestSuite) styled(
	where string,
	what string,
	text string,
) {
	if text == "" {
		s.Failf("empty", "%s: %s is empty", where, what)

		return
	}
	first := []rune(text)[0]
	s.Falsef(unicode.IsLower(first), "%s: %s starts with a small letter: %q", where, what, text)
	s.Falsef(strings.HasSuffix(text, "."), "%s: %s ends with a period: %q", where, what, text)
}

// TestNamesUnique: no two commands under one parent have one name.
// Cobra runs the first of them and hides the other: when a definition's
// group goes Under a command written by hand that AttachLocal is not given,
// the definition makes a second command of that name, and each command
// under the hand-written one is gone.
func (s *RootTestSuite) TestNamesUnique() {
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		seen := map[string]bool{}
		for _, sub := range c.Commands() {
			s.False(seen[sub.Name()], "%s has two %s commands", c.CommandPath(), sub.Name())
			seen[sub.Name()] = true
			walk(sub)
		}
	}
	walk(rootCmd)
}

// TestEveryBehaviorCommandIsAttached finds each behavior command in the
// binary's own tree. The behaviors' generated commands register through
// the import of internal/behaviors/all/gen in client.go: without it they
// are in no tree, and a test in their own package still passes.
func (s *RootTestSuite) TestEveryBehaviorCommandIsAttached() {
	for _, b := range behavior.All() {
		if !b.CLI {
			continue
		}
		for _, m := range b.Methods {
			words := strings.Fields(b.Command(m))[1:]
			found, _, err := rootCmd.Find(words)
			s.Require().NoError(err, b.Command(m))
			s.Equal(m.Name, found.Name(), "%s is not in the tree", b.Command(m))
		}
	}
}

// TestEveryHostCommandNeedsATarget: each command that runs on hosts, a
// read too, has a --target with no default, which MarkFlagRequired
// requires. A command with no --target is refused: it never goes to _all,
// the whole fleet.
func (s *RootTestSuite) TestEveryHostCommandNeedsATarget() {
	s.Nil(clientNodeCmd.PersistentFlags().Lookup("target"))
	// open are the commands whose --target is not there, has a default, or
	// is not required.
	var open []string
	for _, b := range behavior.All() {
		if !b.CLI {
			continue
		}
		for _, m := range b.Methods {
			found, _, err := rootCmd.Find(strings.Fields(b.Command(m))[1:])
			s.Require().NoError(err)
			f := found.Flags().Lookup("target")
			if f == nil || f.DefValue != "" ||
				len(f.Annotations[cobra.BashCompOneRequiredFlag]) == 0 {
				open = append(open, b.Command(m))
			}
		}
	}
	s.Empty(open)
}

// userSkillsText is the text of each skill that a user installs.
func userSkillsText(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	err := fs.WalkDir(skills.Installed(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(skills.Installed(), p)
		b.Write(data)

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	return b.String()
}

// groups is the path of each command that has commands under it, below root,
// and of each command of the root, such as version and xbuild.
func groups(c *cobra.Command, out map[string]bool) {
	for _, sub := range c.Commands() {
		if sub.Hidden || sub.Name() == "help" || sub.Name() == "completion" {
			continue
		}
		if !c.HasParent() {
			out[sub.Name()] = true
		}
		if sub.HasSubCommands() {
			out[strings.TrimPrefix(sub.CommandPath(), "osapi ")] = true
			groups(sub, out)
		}
	}
}

// taughtAsASet are the groups whose commands a skill teaches through a
// catalog of the binary, not one by one, and why.
var taughtAsASet = map[string]string{
	"client node": "behaviors: osapi dsl behavior list|get reads each one's definition, " +
		"and the osapi skill routes to it",
	"dsl": "authoring osapi: the dev skills teach it, to a person with the source",
}

// TestSkillsTeachEachGroup: each command group is named by a skill that a
// user installs, or is under a group that a catalog teaches, so a person with
// only the binary can learn it (osapi-io/osapi#1473).
func (s *RootTestSuite) TestSkillsTeachEachGroup() {
	text := userSkillsText(s.T())
	all := map[string]bool{}
	groups(rootCmd, all)
	var missing []string
	for g := range all {
		if strings.Contains(text, "osapi "+g) || inSet(g) {
			continue
		}
		missing = append(missing, g)
	}
	sort.Strings(missing)
	for _, g := range missing {
		s.Failf("no skill names the group", "osapi %s: no skill that a user installs names it; "+
			"add it to a reference of osapi-operations or osapi, with its --json use", g)
	}
	for set := range taughtAsASet {
		if !strings.Contains(text, "osapi "+set) {
			s.Failf("no skill teaches the set", "osapi %s: a skill must teach the set", set)
		}
	}
}

// inSet is whether g is under a group that a catalog teaches.
func inSet(
	g string,
) bool {
	for set := range taughtAsASet {
		if strings.HasPrefix(g, set+" ") {
			return true
		}
	}

	return false
}

// TestSkillsTeachTheSDK: the SDK skill teaches each service from the SDK's
// catalog, and each service in it has a doc to teach. It names each package
// of the extension kit, whose names the catalog has.
func (s *RootTestSuite) TestSkillsTeachTheSDK() {
	text := userSkillsText(s.T())
	for _, c := range []string{"osapi sdk list", "osapi sdk get"} {
		if !strings.Contains(text, c) {
			s.Failf("the SDK skill misses a command",
				"the osapi-sdk skill must teach %s, the catalog of each service", c)
		}
	}
	for _, p := range extension.Packages() {
		if !strings.Contains(text, p.Path) {
			s.Failf("the SDK skill misses a package of the kit",
				"the osapi-sdk skill must name %s, a package of the extension kit", p.Path)
		}
	}
	for _, svc := range sdkclient.Services() {
		if strings.TrimSpace(svc.Doc) == "" {
			s.Failf(
				"an SDK service has no doc",
				"SDK service %s has no doc in the catalog",
				svc.Name,
			)
		}
	}
}

// TestSkillsTeachTheExtensions: each command that writes, builds, signs or
// stops an extension is named with --json on one line of a skill that a user
// installs, so a person with only the binary learns each one
// (osapi-io/osapi#2345).
func (s *RootTestSuite) TestSkillsTeachTheExtensions() {
	lines := strings.Split(userSkillsText(s.T()), "\n")
	tests := []struct {
		name    string
		command string
	}{
		{name: "the extensions of the binary", command: "extension"},
		{name: "the extensions of the fleet", command: "client extension"},
		{name: "the build keys and the signatures", command: "client build"},
		{name: "the build with an extension", command: "xbuild"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			found, _, err := rootCmd.Find(strings.Fields(tc.command))
			s.Require().NoError(err)
			all := map[string]bool{tc.command: true}
			commandPaths(found, all)
			var unnamed []string
			for c := range all {
				sub, _, err := rootCmd.Find(strings.Fields(c))
				s.Require().NoError(err)
				named := slices.ContainsFunc(lines, func(l string) bool {
					return strings.Contains(l, "osapi "+c+" ") && strings.Contains(l, "--json")
				})
				if !sub.HasSubCommands() && !named {
					unnamed = append(unnamed, c)
				}
			}
			s.Empty(unnamed)
		})
	}
}

// repoPath is a path into osapi's repository, which a user does not have.
var repoPath = regexp.MustCompile(
	`(^|[\s(\x60])(internal|cmd|test|ui/src|docs/docs)/[\w./-]+|\.go\b`,
)

// TestSkillsPointAtNoSource: a skill that a user installs names no file of
// the repository: a Go import path is the only path it has.
func (s *RootTestSuite) TestSkillsPointAtNoSource() {
	for _, line := range strings.Split(userSkillsText(s.T()), "\n") {
		if repoPath.MatchString(line) {
			s.Failf("a user skill points at the source", "%q", strings.TrimSpace(line))
		}
	}
}

// docsCLI is the URL of the CLI pages of the docs site. The page of a
// command is at its words after osapi, joined by a slash.
const docsCLI = "https://osapi-io.github.io/osapi/sidebar/usage/cli/"

// commandWords are the words after osapi in a command, such as "client job
// list" of osapi client job list --json, or of /usr/local/bin/osapi.
var commandWords = regexp.MustCompile(`(?:^|[\s\x60/])osapi((?: [a-z][a-z-]*)+)`)

// codeSpan is a span of code in a line of markdown.
var codeSpan = regexp.MustCompile("`[^`]+`")

// commandPaths adds the path of each command below c, less osapi, to out.
func commandPaths(
	c *cobra.Command,
	out map[string]bool,
) {
	for _, sub := range c.Commands() {
		if sub.Hidden || sub.Name() == "help" || sub.Name() == "completion" {
			continue
		}
		out[strings.TrimPrefix(sub.CommandPath(), "osapi ")] = true
		commandPaths(sub, out)
	}
}

// namedCommands are the commands of known that text names in code: in a
// span of code, or in a line of a fenced block. Each is the longest path of
// known that the words start with.
func namedCommands(
	text string,
	known map[string]bool,
) []string {
	out := map[string]bool{}
	fenced := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced

			continue
		}
		code := codeSpan.FindAllString(line, -1)
		if fenced {
			code = []string{line}
		}
		for _, c := range code {
			for _, m := range commandWords.FindAllStringSubmatch(c, -1) {
				words := strings.Fields(m[1])
				for n := len(words); n > 0; n-- {
					if p := strings.Join(words[:n], " "); known[p] {
						out[p] = true

						break
					}
				}
			}
		}
	}
	names := make([]string, 0, len(out))
	for c := range out {
		names = append(names, c)
	}
	sort.Strings(names)

	return names
}

// TestSkillsLinkTheirCommands: each skill that a user installs links the
// page of each command that it names, so an agent with only the binary finds
// the flags, the examples and the JSON of the command.
func (s *RootTestSuite) TestSkillsLinkTheirCommands() {
	known := map[string]bool{}
	commandPaths(rootCmd, known)
	dirs, err := fs.ReadDir(skills.Installed(), ".")
	s.Require().NoError(err)
	s.Require().NotEmpty(dirs)
	for _, d := range dirs {
		s.Run(d.Name(), func() {
			var b strings.Builder
			err := fs.WalkDir(
				skills.Installed(),
				d.Name(),
				func(p string, e fs.DirEntry, err error) error {
					if err != nil || e.IsDir() {
						return err
					}
					data, err := fs.ReadFile(skills.Installed(), p)
					b.Write(data)

					return err
				},
			)
			s.Require().NoError(err)
			text := b.String()
			commands := namedCommands(text, known)
			s.NotEmpty(commands)
			var unlinked []string
			for _, c := range commands {
				if !strings.Contains(text, "("+docsCLI+strings.ReplaceAll(c, " ", "/")+")") {
					unlinked = append(unlinked, c)
				}
			}
			s.Empty(unlinked)
		})
	}
}

// binary runs the commands of a path of the cost check in this binary.
type binary struct{}

// Ask runs args in the process, and gives what the command printed.
func (binary) Ask(
	args []string,
) ([]byte, error) {
	rootCmd.SetArgs(args)
	var err error
	out := cli.Capture(func() { err = rootCmd.Execute() })
	rootCmd.SetArgs(nil)
	// --json binds to a variable, which the next command reads.
	jsonOutput = false

	return []byte(out), err
}

// Command gives the path of the command of args, and an error when the
// binary has no such command or the command has no such flag.
func (binary) Command(
	args []string,
) (string, error) {
	var words []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			break
		}
		words = append(words, a)
	}
	// Cobra adds help when the tree runs, and Command does not run it.
	rootCmd.InitDefaultHelpCmd()
	c, rest, err := rootCmd.Find(words)
	if err != nil {
		return "", err
	}
	if !c.Runnable() {
		return "", fmt.Errorf("%s is not a command", strings.Join(words, " "))
	}
	if err := c.ValidateArgs(rest); err != nil {
		return "", err
	}
	path := c.CommandPath()
	// help gives the page of a command, so the agent must know the command
	// first. Command does not run help, so it checks the topic itself.
	if path == "osapi help" && len(rest) > 0 {
		t, left, err := rootCmd.Find(rest)
		if err != nil || len(left) > 0 {
			return "", fmt.Errorf("help has no topic %s", strings.Join(rest, " "))
		}
		path = t.CommandPath()
	}
	for i, a := range args {
		// A - alone is the value of the flag before it: standard input.
		if !strings.HasPrefix(a, "-") || a == command.Stdin {
			continue
		}
		name, value, ok := strings.Cut(strings.TrimLeft(a, "-"), "=")
		f := c.Flag(name)
		if f == nil {
			return "", fmt.Errorf("%s has no flag %s", c.CommandPath(), a)
		}
		if !ok && i+1 < len(args) {
			value = args[i+1]
		}
		// The binary refuses a secret in a flag: the shell history keeps it.
		if strings.HasSuffix(f.Usage, command.SecretHelp) && value != command.Stdin &&
			!secret.Value(value).IsReference() {
			return "", fmt.Errorf("%s --%s takes a reference or -, not %s",
				c.CommandPath(), name, value)
		}
	}

	return path, nil
}

// TestSkillsKeepTheirBudget: each skill that a user installs costs an agent
// no more than its budget in eval.BudgetFile: the bytes of SKILL.md and of
// its references, and the steps and the bytes of each common task. Run it
// with -v for the numbers.
func (s *RootTestSuite) TestSkillsKeepTheirBudget() {
	measured, err := eval.Cost(skills.Installed(), eval.BudgetFile, binary{})
	s.Require().NoError(err)
	s.Require().NotEmpty(measured)
	for _, sk := range measured {
		s.Run(sk.Name, func() {
			s.T().Log("\n" + strings.Join(sk.Lines, "\n"))
			s.Empty(sk.Over)
		})
	}
}

// TestBinaryCommand: the cost check refuses what the binary refuses: a
// command, a flag, or a value in a secret flag.
func (s *RootTestSuite) TestBinaryCommand() {
	tests := []struct {
		name         string
		args         string
		validateFunc func(string, error)
	}{
		{
			name: "when a secret flag reads standard input it gives the command",
			args: "controller token validate --token - --json",
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("osapi controller token validate", got)
			},
		},
		{
			name: "when a secret flag gets a reference it gives the command",
			args: "controller token validate --token=secret://default/token --json",
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("osapi controller token validate", got)
			},
		},
		{
			name: "when a secret flag gets a value it fails",
			args: "controller token validate --token example-token --json",
			validateFunc: func(_ string, err error) {
				s.EqualError(err, "osapi controller token validate --token takes "+
					"a reference or -, not example-token")
			},
		},
		{
			name: "when help names a command it gives the command of the topic",
			args: "help client node --json",
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("osapi client node", got)
			},
		},
		{
			name: "when help names no command it fails",
			args: "help token generate --json",
			validateFunc: func(_ string, err error) {
				s.EqualError(err, "help has no topic token generate")
			},
		},
		{
			name: "when the command has no such flag it fails",
			args: "controller token validate --nope",
			validateFunc: func(_ string, err error) {
				s.EqualError(err, "osapi controller token validate has no flag --nope")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(binary{}.Command(strings.Fields(tc.args)))
		})
	}
}

// TestSpecsEndWithNotYet: each DSL spec, and the specs of the SDK and of the
// config, end with what is not built, so an agent that reads to the end
// stops there and tells the person.
func (s *RootTestSuite) TestSpecsEndWithNotYet() {
	specs := map[string]guide.Spec{
		"sdk":    sdkspec.Spec(types.All(), sdkclient.Services(), extension.Packages()),
		"config": config.Spec(),
	}
	for _, p := range dslPages() {
		specs[p.Slug] = p.Spec
	}
	for name, spec := range specs {
		s.Run(name, func() {
			sections := spec.Sections()
			s.Require().NotEmpty(sections)
			last := sections[len(sections)-1]
			s.Equal(guide.KindNotYet, last.Kind)
			s.NotEmpty(last.Terms)
		})
	}
}

func (s *RootTestSuite) TestGate() {
	tests := []struct {
		name    string
		path    string
		ledger  string
		wantErr string
	}{
		{
			name: "when a unit starts and its migration is pending, the start is the error",
			path: "osapi controller start",
			wantErr: "osapi-controller: a migration of this build that moves the state of the " +
				"unit is pending: run osapi install, which runs it: gate-test",
		},
		{
			name:   "when a unit starts and its migration ran, it starts",
			path:   "osapi controller start",
			ledger: `{"rows":[{"name":"gate-test","result":"ok"}]}`,
		},
		{
			name: "when a unit starts that no pending migration names, it starts",
			path: "osapi agent start",
		},
		{
			name: "when the command is not of a unit, it runs",
			path: "osapi install",
		},
	}

	migration.Register(migration.Define(1, "gate-test", "v0.4.0", "Gate", nil, nil,
		migration.Stops("osapi-controller")))
	defer migration.Unregister("gate-test")
	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := memfs.New()
			s.Require().NoError(vfs.MkdirAll("/var/lib/osapi", 0o755))
			if tt.ledger != "" {
				s.Require().
					NoError(avfs.WriteFile(vfs, migration.LedgerFile, []byte(tt.ledger), 0o644))
			}
			err := gate(vfs, tt.path)
			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}
