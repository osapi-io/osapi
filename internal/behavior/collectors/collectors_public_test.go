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

package collectors_test

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/osapi-io/gohai/pkg/gohai/collector"
	"github.com/osapi-io/gohai/pkg/gohai/extensiontest"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/behavior/collectors/collectorstest"
	"github.com/osapi-io/osapi/internal/guide"
)

type CollectorsPublicTestSuite struct {
	suite.Suite
}

func (s *CollectorsPublicTestSuite) TearDownSubTest() {
	collectors.ResetListFn()
	collectors.ResetNewCommandFn()
	collectors.ResetNewExtensionCommandFn()
	collectors.ResetExtensionsFn()
}

func (s *CollectorsPublicTestSuite) TestList() {
	tests := []struct {
		name             string
		command          func() *cobra.Command
		extensionCommand func() *cobra.Command
		validateFunc     func(specs []collectors.Spec, err error)
	}{
		{
			name: "when gohai lists its collectors, the gohai extensions of the binary come last",
			validateFunc: func(specs []collectors.Spec, err error) {
				s.Require().NoError(err)
				names := make([]string, 0, len(specs))
				for _, c := range specs {
					names = append(names, c.Name)
				}
				s.Contains(names, "dns")
				s.Contains(names, "sysctl")
				s.Equal(collectorstest.Name, names[len(names)-1])
			},
		},
		{
			name: "when the command fails",
			command: func() *cobra.Command {
				return &cobra.Command{
					Use:                "collector",
					DisableFlagParsing: true,
					RunE:               func(*cobra.Command, []string) error { return errors.New("no catalog") },
				}
			},
			validateFunc: func(specs []collectors.Spec, err error) {
				s.EqualError(err, "osapi agent collector list: no catalog")
				s.Nil(specs)
			},
		},
		{
			name: "when the command does not print JSON",
			command: func() *cobra.Command {
				return &cobra.Command{
					Use:                "collector",
					DisableFlagParsing: true,
					Run: func(c *cobra.Command, _ []string) {
						//nolint:errcheck // the row checks what the command wrote
						_, _ = io.WriteString(c.OutOrStdout(), "not json")
					},
				}
			},
			validateFunc: func(specs []collectors.Spec, err error) {
				s.ErrorContains(err, "decode osapi agent collector list:")
				s.Nil(specs)
			},
		},
		{
			name: "when the get of an extension fails",
			extensionCommand: func() *cobra.Command {
				return &cobra.Command{
					Use:                "extension",
					DisableFlagParsing: true,
					RunE:               func(*cobra.Command, []string) error { return errors.New("no catalog") },
				}
			},
			validateFunc: func(specs []collectors.Spec, err error) {
				s.EqualError(err, "osapi extension get --name test.raid: no catalog")
				s.Nil(specs)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.command != nil {
				collectors.SetNewCommandFn(tc.command)
			}
			if tc.extensionCommand != nil {
				collectors.SetNewExtensionCommandFn(tc.extensionCommand)
			}
			tc.validateFunc(collectors.List())
		})
	}
}

func (s *CollectorsPublicTestSuite) TestExtensions() {
	tests := []struct {
		name         string
		command      func() *cobra.Command
		validateFunc func(specs []collectors.Spec, err error)
	}{
		{
			name: "when the binary has a gohai extension, gohai describes its fields and reads, the declared reads too",
			validateFunc: func(specs []collectors.Spec, err error) {
				s.Require().NoError(err)
				s.Require().Len(specs, 1)
				s.Equal(collectorstest.Name, specs[0].Name)
				s.Equal([]collectors.Field{{Name: "disks", Type: "[]string"}}, specs[0].Fields)
				s.Equal("collector.Of[collectorstest.Raid].NewWith(src)", specs[0].Constructor)
				s.Contains(specs[0].Reads, collectors.Reads{
					Platform: "debian",
					Files: []string{
						collectorstest.File,
						collectorstest.ContentDir,
						collectorstest.HomeFile,
					},
					Commands: []string{collectorstest.ContentCommand},
				})
				s.Contains(specs[0].Reads, collectors.Reads{
					Platform: "darwin",
					Files:    []string{collectorstest.File},
					Commands: []string{},
				})
			},
		},
		{
			name: "when the get of an extension fails",
			command: func() *cobra.Command {
				return &cobra.Command{
					Use:                "extension",
					DisableFlagParsing: true,
					RunE:               func(*cobra.Command, []string) error { return errors.New("no catalog") },
				}
			},
			validateFunc: func(specs []collectors.Spec, err error) {
				s.EqualError(err, "osapi extension get --name test.raid: no catalog")
				s.Nil(specs)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.command != nil {
				collectors.SetNewExtensionCommandFn(tc.command)
			}
			tc.validateFunc(collectors.Extensions())
		})
	}
}

func (s *CollectorsPublicTestSuite) TestExtensionItems() {
	tests := []struct {
		name         string
		command      func() *cobra.Command
		validateFunc func(items []collectors.Item, err error)
	}{
		{
			name: "when the binary has a gohai extension, it is an item with its kind and module",
			validateFunc: func(items []collectors.Item, err error) {
				s.Require().NoError(err)
				s.Require().Len(items, 1)
				s.Equal(collectorstest.Name, items[0].Name)
				s.Equal("collector", items[0].Kind)
				s.Equal("github.com/osapi-io/osapi", items[0].Module)
			},
		},
		{
			name: "when the list of the extensions fails",
			command: func() *cobra.Command {
				return &cobra.Command{
					Use:                "extension",
					DisableFlagParsing: true,
					RunE:               func(*cobra.Command, []string) error { return errors.New("no catalog") },
				}
			},
			validateFunc: func(items []collectors.Item, err error) {
				s.EqualError(err, "osapi extension list: no catalog")
				s.Nil(items)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.command != nil {
				collectors.SetNewExtensionCommandFn(tc.command)
			}
			tc.validateFunc(collectors.ExtensionItems())
		})
	}
}

func (s *CollectorsPublicTestSuite) TestExtensionProblems() {
	tests := []struct {
		name         string
		extensions   []collector.Extension
		validateFunc func(problems []extensiontest.Problem)
	}{
		{
			name: "when each gohai extension of the binary passes each rule, there is no problem",
			validateFunc: func(problems []extensiontest.Problem) {
				s.Empty(problems)
			},
		},
		{
			name: "when a gohai extension breaks a rule, the problem names the extension and the rule",
			extensions: []collector.Extension{collector.New(
				"raid",
				collector.CategoryHardware,
				func(context.Context, source.Sources, collector.FactReader) (*struct{}, error) {
					return nil, nil
				},
			)},
			validateFunc: func(problems []extensiontest.Problem) {
				s.Require().NotEmpty(problems)
				s.Equal("raid", problems[0].Extension)
				s.Equal(extensiontest.RuleName, problems[0].Rule)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.extensions != nil {
				collectors.SetExtensionsFn(func() []collector.Extension { return tc.extensions })
			}
			tc.validateFunc(collectors.ExtensionProblems())
		})
	}
}

func (s *CollectorsPublicTestSuite) TestCreate() {
	tests := []struct {
		name         string
		command      func() *cobra.Command
		validateFunc func(paths []string, err error)
	}{
		{
			name: "when gohai writes the module, each path is in the module",
			command: func() *cobra.Command {
				return &cobra.Command{
					Use:                "extension",
					DisableFlagParsing: true,
					RunE: func(c *cobra.Command, args []string) error {
						s.Equal([]string{
							"create", "--name", "acme.raid", "--dir", "acme-raid",
							"--module", "example.com/acme/gohai-raid", "--json",
						}, args)
						_, err := io.WriteString(c.OutOrStdout(),
							`{"files":[{"path":"acme-raid/go.mod"},{"path":"README.md"}]}`)

						return err
					},
				}
			},
			validateFunc: func(paths []string, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"go.mod", "README.md"}, paths)
			},
		},
		{
			name: "when gohai's create fails, it is the error",
			command: func() *cobra.Command {
				return &cobra.Command{
					Use:                "extension",
					DisableFlagParsing: true,
					RunE:               func(*cobra.Command, []string) error { return errors.New("taken") },
				}
			},
			validateFunc: func(paths []string, err error) {
				s.ErrorContains(err, "osapi extension create --name acme.raid")
				s.ErrorContains(err, "taken")
				s.Nil(paths)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			collectors.SetNewExtensionCommandFn(tc.command)
			tc.validateFunc(
				collectors.Create("acme.raid", "acme-raid", "example.com/acme/gohai-raid"),
			)
		})
	}
}

func (s *CollectorsPublicTestSuite) TestExtensionNames() {
	tests := []struct {
		name string
		want []string
	}{
		{
			name: "when the binary has a gohai extension, it has its name",
			want: []string{collectorstest.Name},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, collectors.ExtensionNames())
		})
	}
}

func (s *CollectorsPublicTestSuite) TestAppend() {
	base := guide.Spec{
		Kinds: []guide.Kind{{Kind: "definition", Title: "Definition"}},
		Terms: []guide.Term{{Kind: "definition", Name: "Define"}},
	}

	tests := []struct {
		name         string
		listFn       func() ([]collectors.Spec, error)
		validateFunc func(got guide.Spec)
	}{
		{
			name: "when the list has each collector",
			validateFunc: func(got guide.Spec) {
				specs, err := collectors.List()
				s.Require().NoError(err)
				s.Len(got.Of(collectors.Kind), len(specs))
			},
		},
		{
			name: "when the list fails",
			listFn: func() ([]collectors.Spec, error) {
				return nil, errors.New("no catalog")
			},
			validateFunc: func(got guide.Spec) {
				s.Equal([]guide.Term{{
					Kind: collectors.Kind,
					Name: "gohai collectors",
					Does: "The list of the collectors failed: no catalog.",
					When: "Run osapi agent collector list to see them.",
				}}, got.Of(collectors.Kind))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.listFn != nil {
				collectors.SetListFn(tc.listFn)
			}
			got := collectors.Append(base)
			s.Len(base.Kinds, 1)
			s.Len(base.Terms, 1)
			s.Equal(guide.Kind{Kind: collectors.Kind, Title: "gohai collectors"}, got.Kinds[1])
			s.Equal(base.Terms[0], got.Terms[0])
			tc.validateFunc(got)
		})
	}
}

func (s *CollectorsPublicTestSuite) TestTerms() {
	tests := []struct {
		name     string
		spec     collectors.Spec
		wantDoes string
		wantWhen string
	}{
		{
			name: "when the collector reads files and runs commands",
			spec: collectors.Spec{
				Name: "dns", Package: "github.com/osapi-io/gohai/pkg/gohai/collectors/dns",
				Constructor: "dns.Key.NewWith(src)",
				Fields:      []collectors.Field{{Name: "nameservers"}, {Name: "search"}},
				Reads: []collectors.Reads{
					{
						Platform: "debian",
						Files:    []string{"/etc/resolv.conf"},
						Commands: []string{"resolvectl dns", "resolvectl domain"},
					},
					{Platform: "rhel"},
					{Platform: "darwin", Files: []string{"/Library/Preferences"}},
				},
			},
			wantDoes: "Returns nameservers, search. Read it with dns.Key.Collect(ctx, h.Sources(), nil).",
			wantWhen: "An example's fake host gives, on debian: Exists for /etc/resolv.conf, " +
				"Prints for resolvectl dns; resolvectl domain. On rhel: nothing. With content, " +
				"it reads more under those paths. osapi agent collector get --name dns shows it in full; " +
				"dns is its package.",
		},
		{
			name: "when the collector reads in the home of each user, the fake host does not give it",
			spec: collectors.Spec{
				Name: "ssh", Package: "github.com/osapi-io/gohai/pkg/gohai/collectors/ssh",
				Constructor: "ssh.Key.NewWith(src)",
				Reads: []collectors.Reads{
					{Platform: "debian", Files: []string{"/etc/passwd", "~/.ssh/authorized_keys"}},
				},
			},
			wantDoes: "Returns no fields. Read it with ssh.Key.Collect(ctx, h.Sources(), nil).",
			wantWhen: "An example's fake host gives, on debian: Exists for /etc/passwd. With content, " +
				"it reads more under those paths. osapi agent collector get --name ssh shows it in full; " +
				"ssh is its package.",
		},
		{
			name: "when the collector reads only macOS",
			spec: collectors.Spec{
				Name: "launchd", Package: "github.com/osapi-io/gohai/pkg/gohai/collectors/launchd",
				Constructor: "launchd.Key.NewWith(src)",
				Reads: []collectors.Reads{
					{Platform: "darwin", Commands: []string{"launchctl print system"}},
				},
			},
			wantDoes: "Returns no fields. Read it with launchd.Key.Collect(ctx, h.Sources(), nil).",
			wantWhen: "It reads nothing on Linux: an example cannot give it.",
		},
		{
			name: "when the collector reads the network and has no fields",
			spec: collectors.Spec{
				Name:        "ec2",
				Constructor: "ec2.Key.NewWith(src)",
				Network:     "the metadata service of ec2, over HTTP",
			},
			wantDoes: "Returns no fields. Read it with ec2.Key.Collect(ctx, src, nil); " +
				"it reads the metadata service of ec2, over HTTP, not the host.",
			wantWhen: "Not on a host: an example cannot give it.",
		},
		{
			name: "when the collector is a gohai extension, its command shows it",
			spec: collectors.Spec{
				Name:        "acme.raid",
				Package:     "github.com/acme/gohai-raid",
				Constructor: "collector.Of[raid.Info].NewWith(src)",
				Fields:      []collectors.Field{{Name: "disks", Type: "int"}},
				Reads: []collectors.Reads{
					{Platform: "debian", Files: []string{"/proc/mdstat"}},
				},
			},
			wantDoes: "Returns disks. Read it with collector.Of[raid.Info].Collect(ctx, h.Sources(), nil).",
			wantWhen: "An example's fake host gives, on debian: Exists for /proc/mdstat. With content, " +
				"it reads more under those paths. osapi extension get --name acme.raid shows it in full; " +
				"gohai-raid is its package.",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := collectors.Terms([]collectors.Spec{tc.spec})
			s.Require().Len(got, 1)
			s.Equal(collectors.Kind, got[0].Kind)
			s.Equal(tc.spec.Name, got[0].Name)
			s.Equal(tc.wantDoes, got[0].Does)
			s.Equal(tc.wantWhen, got[0].When)
		})
	}
}

func TestCollectorsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CollectorsPublicTestSuite))
}
