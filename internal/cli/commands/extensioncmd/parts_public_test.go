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

package extensioncmd_test

import (
	"context"
	"errors"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/cli/commands/extensioncmd"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/reconciler"
)

// testPkg is the package that registers the parts of the tests.
const testPkg = "github.com/osapi-io/osapi/internal/cli/commands/extensioncmd_test"

// raid is the gohai extension of the tests.
var raid = collectors.Item{
	Name:          "acme.raid",
	Kind:          "collector",
	Module:        "github.com/acme/gohai-raid",
	ModuleVersion: "v1.2.0",
}

// registerParts registers a part of each kind of an extension, and a
// built-in behavior, and returns the function that removes them.
func registerParts() func() {
	behavior.Register(behavior.Define("acme.hello", "The greeting", behavior.Node))
	behavior.Register(behavior.Define("plain", "A built-in", behavior.Node))
	endpoint.Register(endpoint.Define("acme.greet", "The greetings"))
	reconciler.Register(reconciler.Define("acme.tick", "Does nothing.",
		func(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
			return reconciler.Result{}, nil
		}))

	return func() {
		behavior.Unregister("acme.hello")
		behavior.Unregister("plain")
		endpoint.Unregister("acme.greet")
		reconciler.Unregister("acme.tick")
	}
}

// partsDeps are deps with raid and the build information info.
func partsDeps(
	info *debug.BuildInfo,
) extensioncmd.Deps {
	return extensioncmd.Deps{
		Collectors: func() ([]collectors.Item, error) { return []collectors.Item{raid}, nil },
		Build:      func() (*debug.BuildInfo, bool) { return info, info != nil },
	}
}

type PartsPublicTestSuite struct {
	suite.Suite
}

func (s *PartsPublicTestSuite) TestItems() {
	part := func(name, kind, module, version string) collectors.Item {
		return collectors.Item{Name: name, Kind: kind, Module: module, ModuleVersion: version}
	}
	tests := []struct {
		name         string
		deps         extensioncmd.Deps
		validateFunc func(items []collectors.Item, err error)
	}{
		{
			name: "when the binary has a collector and a part of each kind, each is an item " +
				"with the module that has its package, the longest",
			deps: partsDeps(&debug.BuildInfo{
				Main: debug.Module{Path: "example.com/main"},
				Deps: []*debug.Module{
					{Path: "github.com/osapi-io/osapi", Version: "v1.4.0"},
					{Path: "github.com/osapi-io/osapi/internal/cli", Version: "v0.4.0"},
					{Path: "github.com/osapi-io/osapi/internal/clix", Version: "v9.0.0"},
				},
			}),
			validateFunc: func(items []collectors.Item, err error) {
				s.Require().NoError(err)
				m := "github.com/osapi-io/osapi/internal/cli"
				s.Equal([]collectors.Item{
					raid,
					part("acme.hello", "behavior", m, "v0.4.0"),
					part("acme.greet", "endpoint", m, "v0.4.0"),
					part("acme.tick", "reconciler", m, "v0.4.0"),
				}, items)
			},
		},
		{
			name: "when a replace points the module to a directory, it is (devel)",
			deps: partsDeps(&debug.BuildInfo{
				Main: debug.Module{Path: "example.com/main"},
				Deps: []*debug.Module{{
					Path: "github.com/osapi-io/osapi", Version: "v1.4.0",
					Replace: &debug.Module{Path: "../osapi"},
				}},
			}),
			validateFunc: func(items []collectors.Item, err error) {
				s.Require().NoError(err)
				s.Equal(
					part("acme.hello", "behavior", "github.com/osapi-io/osapi", "(devel)"),
					items[1],
				)
			},
		},
		{
			name: "when the package is of the main module, it is its version",
			deps: partsDeps(&debug.BuildInfo{
				Main: debug.Module{Path: testPkg, Version: "v0.1.0"},
			}),
			validateFunc: func(items []collectors.Item, err error) {
				s.Require().NoError(err)
				s.Equal(part("acme.tick", "reconciler", testPkg, "v0.1.0"), items[3])
			},
		},
		{
			name: "when no module has the package, or there is no build information, it has none",
			deps: partsDeps(nil),
			validateFunc: func(items []collectors.Item, err error) {
				s.Require().NoError(err)
				s.Equal(part("acme.greet", "endpoint", "", ""), items[2])
				d := partsDeps(&debug.BuildInfo{Main: debug.Module{Path: "example.com/main"}})
				items, err = d.Items()
				s.Require().NoError(err)
				s.Equal(part("acme.greet", "endpoint", "", ""), items[2])
			},
		},
		{
			name: "when the list of the gohai extensions fails, it is the error",
			deps: extensioncmd.Deps{
				Collectors: func() ([]collectors.Item, error) { return nil, errors.New("no catalog") },
			},
			validateFunc: func(items []collectors.Item, err error) {
				s.EqualError(err, "no catalog")
				s.Nil(items)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer registerParts()()
			tc.validateFunc(tc.deps.Items())
		})
	}
}

func TestPartsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PartsPublicTestSuite))
}
