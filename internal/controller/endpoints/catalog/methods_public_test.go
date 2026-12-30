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

package catalog_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/area"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/all"
	"github.com/osapi-io/osapi/internal/controller/endpoints/catalog"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

// TestGet: the catalog is what the registries have when it runs.
func (s *MethodsPublicTestSuite) TestGet() {
	s.Run("when it lists the behaviors each field has its doc", func() {
		got, err := catalog.Get(context.Background(), catalog.Deps{}, catalog.GetInput{})
		s.Require().NoError(err)

		var served int
		for _, b := range behavior.All() {
			if b.API || b.Internal {
				served++
			}
		}
		s.Len(got.Behaviors, served, "each served and each internal behavior")
		s.Require().Len(got.Areas, len(area.All))
		s.Equal(string(area.All[0].Name), got.Areas[0].Name, "the areas, in order")
		s.Equal(area.All[0].Label, got.Areas[0].Label)
		s.Equal(authtoken.AllPermissions(), got.Permissions)
		s.Contains(got.Permissions, types.PermCatalogRead)

		s.Require().Len(got.Roles, len(authtoken.Roles()))
		for i, r := range authtoken.Roles() {
			perms, _ := authtoken.RolePermissions(r)
			s.Equal(r, got.Roles[i].Name, "the roles, in order")
			s.Equal(authtoken.RoleDescription(r), got.Roles[i].Description)
			s.Equal(perms, got.Roles[i].Permissions)
			s.Contains(got.Roles[i].Permissions, types.PermCatalogRead,
				"each built-in role reads the catalog, so each can use the UI")
		}

		ops := authtoken.Operations()
		s.Len(got.Operations, len(ops))
		for i, op := range got.Operations {
			s.Equal(ops[string(op.ID)], op.Permission, "the permission of %s", op.ID)
			if i > 0 {
				s.Less(string(got.Operations[i-1].ID), string(op.ID), "in the order of the IDs")
			}
		}
		s.Contains(got.Operations, catalog.Operation{
			ID: "GetCatalog", Permission: types.PermCatalogRead,
		})

		// An input that holds a whole file takes it in a text area, which keeps
		// its line breaks.
		kinds := map[string]types.FieldKind{}
		for _, b := range got.Behaviors {
			for _, m := range b.Methods {
				for _, f := range m.Fields {
					kinds[b.Name+" "+m.Name+" "+f.Name] = f.Kind
				}
			}
		}
		for _, field := range []string{
			"file update content",
			"managedfile update content",
			"service create content",
			"service update content",
		} {
			s.Equal(types.FieldText, kinds[field])
		}

		s.Equal(cli.StatusTones, got.StatusTones)
		s.Equal(cli.CountTones, got.CountTones)
		s.Require().Len(got.HostFamilies, len(behavior.HostFamilies))
		s.Equal(string(behavior.HostFamilies[0]), got.HostFamilies[0])
	})

	// The examples of each behavior run on the
	// first Get only. A second Get has the same behaviors and runs none.
	s.Run("when it is called again it runs no example", func() {
		var runs int
		catalog.SetChains(func(b *behavior.Behavior) []behaviortest.ChainRun {
			runs++

			return behaviortest.Chains(b)
		})

		first, err := catalog.Get(context.Background(), catalog.Deps{}, catalog.GetInput{})
		s.Require().NoError(err)
		once := runs
		// The first Get runs the examples.
		s.Positive(once)

		second, err := catalog.Get(context.Background(), catalog.Deps{}, catalog.GetInput{})
		s.Require().NoError(err)
		s.Equal(once, runs)
		s.Equal(first.Behaviors, second.Behaviors)
	})

	s.Run("when the binary has a gohai extension it lists the fields of its fact", func() {
		catalog.SetCollectorSpecs(func() ([]collectors.Spec, error) {
			return []collectors.Spec{{
				Name:   "acme.raid",
				Fields: []collectors.Field{{Name: "disks", Type: "int", Doc: "The disks."}},
			}}, nil
		})

		got, err := catalog.Get(context.Background(), catalog.Deps{}, catalog.GetInput{})
		s.Require().NoError(err)
		s.Equal([]catalog.Collector{{
			Name:   "acme.raid",
			Fields: []catalog.FactField{{Name: "disks", Type: "int", Doc: "The disks."}},
		}}, got.Collectors)
		s.Equal([]catalog.Endpoint{}, got.Endpoints)
	})

	s.Run("when gohai cannot describe an extension it returns the error", func() {
		catalog.SetCollectorSpecs(func() ([]collectors.Spec, error) {
			return nil, errors.New("describe acme.raid")
		})

		_, err := catalog.Get(context.Background(), catalog.Deps{}, catalog.GetInput{})
		s.EqualError(err, "describe the gohai extensions: describe acme.raid")
	})

	// A behavior registered after a Get is in the
	// next catalog.
	// An example runs on a fake host, whose clock moves at once when a
	// provider waits. On the clock of the system, the examples of service
	// and install waited 10 s, and the first read of the catalog timed out.
	s.Run("when it runs the examples of each behavior, it answers in less than 5 s", func() {
		catalog.ResetChains()
		start := time.Now()
		_, err := catalog.Get(context.Background(), catalog.Deps{}, catalog.GetInput{})
		s.Require().NoError(err)
		s.Less(time.Since(start), 5*time.Second)
	})

	s.Run("when a behavior is registered later it lists it", func() {
		catalog.SetChains(behaviortest.Chains)
		before, err := catalog.Get(context.Background(), catalog.Deps{}, catalog.GetInput{})
		s.Require().NoError(err)

		saved := behavior.All()
		s.T().Cleanup(func() {
			behavior.Reset()
			for _, b := range saved {
				behavior.Register(b)
			}
		})
		behavior.Register(behavior.Define("later", "A behavior registered later",
			behavior.Node, behavior.Internal))

		after, err := catalog.Get(context.Background(), catalog.Deps{}, catalog.GetInput{})
		s.Require().NoError(err)
		s.Len(after.Behaviors, len(before.Behaviors)+1)
		names := make([]string, 0, len(after.Behaviors))
		for _, b := range after.Behaviors {
			names = append(names, b.Name)
		}
		s.Contains(names, "later")
	})

	// The integration suite checks each answer against the full spec.
	s.Run("when the build has an extension the answer agrees with the full spec", func() {
		doc, err := openapi3.NewLoader().LoadFromFile("../../api/gen/api.yaml")
		s.Require().NoError(err)
		g := greet()
		endpoint.Register(g)
		defer endpoint.Unregister(g.Name)

		got, err := catalog.Get(context.Background(), catalog.Deps{}, catalog.GetInput{})
		s.Require().NoError(err)
		data, err := json.Marshal(got)
		s.Require().NoError(err)
		var body any
		s.Require().NoError(json.Unmarshal(data, &body))

		s.Contains(string(data), `"GetAcmeGreetList"`)
		s.Contains(string(data), `"acme.greet:read"`)
		s.NoError(
			doc.Components.Schemas["CatalogResponse"].Value.VisitJSON(body, openapi3.MultiErrors()),
		)
	})
}

// TestSpecEnums: the spec's Permission is each permission, and its
// OperationID each operation that needs one, and its MethodKind each kind
// of a method, so a client checks a value
// when it compiles.
func (s *MethodsPublicTestSuite) TestSpecEnums() {
	doc, err := endpoint.OpenAPI(endpoint.Lookup(catalog.Group.Name()))
	s.Require().NoError(err)

	enum := func(name string) []string {
		values := doc.Components.Schemas[name].Value.Enum
		// A set that an extension adds to has its values in its anyOf.
		if alts := doc.Components.Schemas[name].Value.AnyOf; len(alts) > 0 {
			values = alts[0].Value.Enum
		}
		out := make([]string, 0, len(values))
		for _, v := range values {
			out = append(out, v.(string))
		}

		return out
	}
	s.Equal(authtoken.Strings(authtoken.AllPermissions()), enum("Permission"))
	// The catalog of a build with an extension has its permissions too.
	s.NoError(doc.Components.Schemas["Permission"].Value.VisitJSON("acme.hello:read"))
	s.Error(doc.Components.Schemas["Permission"].Value.VisitJSON("helth:read"))
	ids := enum("OperationID")
	// And the operations of an extension, which are in Pascal case too.
	s.NoError(doc.Components.Schemas["OperationID"].Value.VisitJSON("GetAcmeGreetList"))
	s.Error(doc.Components.Schemas["OperationID"].Value.VisitJSON("get-catalog"))
	s.Len(ids, len(authtoken.Operations()))
	s.Contains(ids, "GetCatalog")
	s.True(slices.IsSorted(ids))
	s.True(catalog.OperationID("GetCatalog").Valid())
	s.False(catalog.OperationID("GetCatalogs").Valid())
	kinds := enum("MethodKind")
	s.Len(kinds, len(types.MethodKind("").Values()))
	s.Contains(kinds, string(types.KindAction))
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	catalog.ResetChains()
	catalog.ResetCollectorSpecs()
}
