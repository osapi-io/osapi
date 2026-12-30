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

package sdkspec_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/sdk/sdkspec"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type SDKSpecPublicTestSuite struct {
	suite.Suite
}

// store is a config whose kind has values that no type of the SDK has, and
// whose content uses the type that has its values.
type store struct {
	Kind    string            `validate:"oneof=file memory"`
	Content types.ContentType `validate:"enum"`
	Only    string            `validate:"oneof=raw"`
}

// file is one file of an upload, whose content copies the values of
// types.ContentType.
type file struct {
	Content string `validate:"required,oneof=template raw"`
}

// upload is a request that holds a list of file and a store.
type upload struct {
	Files []file
	Store *store
	file
}

// TestSpec has the packages, the calls with a call that does not wait, a
// section of the types and one of the services, each service with its
// methods.
func (s *SDKSpecPublicTestSuite) TestSpec() {
	spec := sdkspec.Spec(
		[]types.TypeSpec{{Name: "Shade", Doc: "Shade is a tone.", Values: []string{"light"}}},
		[]client.ServiceSpec{
			{Name: "Hostname", Doc: "The hostname.", Methods: []client.MethodSpec{{Name: "Get"}}},
		},
		[]extension.PackageSpec{{
			Name:     "behavior",
			Path:     "github.com/osapi-io/osapi/pkg/sdk/extension/behavior",
			Synopsis: "Package behavior is a DSL.",
		}},
	)

	s.Len(spec.Of(sdkspec.KindPackage), 3)
	kit := spec.Of(sdkspec.KindKit)
	s.Require().Len(kit, 1)
	s.Equal("github.com/osapi-io/osapi/pkg/sdk/extension/behavior", kit[0].Name)
	s.Equal("Package behavior is a DSL.", kit[0].Does)
	calls := spec.Of(sdkspec.KindCall)
	s.Require().Len(calls, 4)
	s.Equal("NoWait: true", calls[2].Name)
	s.Equal("c.Job.Wait(ctx, id)", calls[3].Name)
	s.Len(spec.Of("type"), 1)
	services := spec.Of(sdkspec.KindService)
	s.Require().Len(services, 1)
	s.Equal("c.Hostname", services[0].Name)
	s.Equal("The hostname. Methods: Get.", services[0].Does)
}

// TestValidate reports each rule that the SDK breaks, and nothing for the
// SDK of this build.
func (s *SDKSpecPublicTestSuite) TestValidate() {
	tests := []struct {
		name  string
		ts    []types.TypeSpec
		ss    []client.ServiceSpec
		ps    []extension.PackageSpec
		rs    []extension.PackageSpec
		st    []reflect.Type
		rules []string
	}{
		{
			name: "when it is the SDK of this build, nothing breaks a rule",
			ts:   types.All(),
			ss:   client.Services(),
			ps:   extension.Packages(),
			rs:   extension.Runtime(),
		},
		{
			name: "when a package of the kit and one of its names have no doc, both are reported",
			ps: []extension.PackageSpec{{
				Name:  "behavior",
				Names: []extension.NameSpec{{Name: "Define"}, {Name: "Register", Doc: "Adds it."}},
			}},
			rules: []string{sdkspec.RuleDoc, sdkspec.RuleDoc},
		},
		{
			name: "when a name of the kit names no internal type, nothing breaks a rule",
			ps: []extension.PackageSpec{{
				Name: "behavior", Doc: "Package behavior is a DSL.",
				Names: []extension.NameSpec{{Name: "Define", Doc: "Defines it."}},
			}},
		},
		{
			name: "when a name of the kit names two internal types, each is reported",
			ps: []extension.PackageSpec{{
				Name: "behavior", Doc: "Package behavior is a DSL.",
				Names: []extension.NameSpec{{
					Name: "Define", Doc: "Defines it.",
					Internal: []string{
						"github.com/osapi-io/osapi/internal/behavior.Behavior",
						"github.com/osapi-io/osapi/internal/job.Client",
					},
				}},
			}},
			rules: []string{sdkspec.RuleInternal, sdkspec.RuleInternal},
		},
		{
			name: "when a package for generated code only is under runtime/, nothing breaks a rule",
			ps: []extension.PackageSpec{{
				Name: "behavior",
				Path: "github.com/osapi-io/osapi/pkg/sdk/extension/behavior",
				Doc:  "Package behavior is a DSL.",
			}},
			rs: []extension.PackageSpec{{
				Name: "server",
				Path: "github.com/osapi-io/osapi/pkg/sdk/extension/runtime/server",
				Doc:  "Package server is the route server. It is for generated code only.",
			}},
		},
		{
			name: "when the catalog has a package for generated code only, both are reported",
			ps: []extension.PackageSpec{{
				Name: "server",
				Path: "github.com/osapi-io/osapi/pkg/sdk/extension/runtime/server",
				Doc:  "Package server is the route server. It is for generated code only.",
			}},
			rules: []string{sdkspec.RuleRuntime, sdkspec.RuleRuntime},
		},
		{
			name: "when a oneof lists values that no type has, or one value, nothing breaks a rule",
			ts:   []types.TypeSpec{contentType},
			st:   []reflect.Type{reflect.TypeFor[store]()},
		},
		{
			name:  "when a oneof lists the values of a type, each field that has it is reported once",
			ts:    []types.TypeSpec{contentType},
			st:    []reflect.Type{reflect.TypeFor[upload](), reflect.TypeFor[file]()},
			rules: []string{sdkspec.RuleOneof},
		},
		{
			name: "when a package of runtime is out of runtime/ with no word of it in its doc, both are reported",
			rs: []extension.PackageSpec{{
				Name: "server",
				Path: "github.com/osapi-io/osapi/pkg/sdk/extension/server",
				Doc:  "Package server is the route server.",
			}},
			rules: []string{sdkspec.RuleRuntime, sdkspec.RuleRuntime},
		},
		{
			name:  "when a type has no doc and no values, both are reported",
			ts:    []types.TypeSpec{{Name: "Bare"}},
			rules: []string{sdkspec.RuleDoc, sdkspec.RuleValues},
		},
		{
			name: "when a struct has fields and no values, only a field with no doc is reported",
			ts: []types.TypeSpec{{
				Name:   "Shape",
				Doc:    "Shape is a struct.",
				Fields: []types.FieldSpec{{Name: "Size", Doc: "Size is its size."}, {Name: "Bare"}},
			}},
			rules: []string{sdkspec.RuleDoc},
		},
		{
			name: "when a service has no doc and is not on the client, both are reported",
			ss: []client.ServiceSpec{{Name: "Nope", Methods: []client.MethodSpec{
				{Name: "Get", Doc: "Get it", Examples: 1},
			}}},
			rules: []string{sdkspec.RuleDoc, sdkspec.RuleClient},
		},
		{
			name: "when a method has no doc, no example and is not on the service, each is reported",
			ss: []client.ServiceSpec{
				{Name: "Hostname", Doc: "The hostname.", Methods: []client.MethodSpec{
					{Name: "Rename"},
				}},
			},
			rules: []string{sdkspec.RuleDoc, sdkspec.RuleExample, sdkspec.RuleClient},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got []string
			in := sdkspec.SDK{
				Types: tc.ts, Services: tc.ss, Packages: tc.ps, Runtime: tc.rs, Structs: tc.st,
			}
			for _, p := range sdkspec.Validate(in) {
				got = append(got, p.Rule)
				s.NotEmpty(p.Fix, "each problem has its fix")
			}
			s.Equal(tc.rules, got)
		})
	}
}

// contentType is types.ContentType, a type for values.
var contentType = types.TypeSpec{
	Name:   "ContentType",
	Doc:    "ContentType is how a file is read.",
	Values: []string{"raw", "template"},
}

func TestSDKSpecPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SDKSpecPublicTestSuite))
}
