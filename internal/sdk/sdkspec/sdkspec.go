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

// Package sdkspec is the Go SDK as data: its spec, which osapi sdk spec get
// prints and the SDK skill is made from, and its checks, which osapi sdk
// validate runs. It reads the SDK's own description of itself, types.All,
// client.Services and extension.Packages, as osapi agent collector reads
// gohai.Collectors.
package sdkspec

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/guide/sdktypes"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The kinds of the SDK's spec.
const (
	// KindPackage is a package of pkg/sdk.
	KindPackage = "package"
	// KindCall is how a call is made and how it fails.
	KindCall = "call"
	// KindService is a service of the client.
	KindService = "service"
	// KindKit is a package of the extension kit.
	KindKit = "kit"
)

// Spec is the SDK: its packages, how a call is made, its types for values,
// the services of its client and the packages of its extension kit.
func Spec(
	ts []types.TypeSpec,
	ss []client.ServiceSpec,
	ps []extension.PackageSpec,
) guide.Spec {
	s := guide.Spec{
		Kinds: []guide.Kind{
			{Kind: KindPackage, Title: "Packages"},
			{Kind: KindCall, Title: "Calls"},
		},
		Terms: []guide.Term{
			{
				Kind: KindPackage,
				Name: "github.com/osapi-io/osapi/pkg/sdk/client",
				Does: "Calls the API of the controller: client.New(url, token) is a Client, and each service of the API is a field of it, such as c.Hostname.",
				When: "In a program that calls osapi. The services below are its fields.",
			},
			{
				Kind: KindPackage,
				Name: "github.com/osapi-io/osapi/pkg/sdk/types",
				Does: "The vocabulary of the API: the permissions, the roles, the targets and each closed set of values, as types with constants, and the shapes that osapi gives, such as Facts, the typed facts of an agent.",
				When: "For each value of a closed set: a constant such as types.ContentRaw, never a string.",
			},
			{
				Kind: KindPackage,
				Name: "github.com/osapi-io/osapi/pkg/sdk/extension",
				Does: "The kit that the built-in parts of osapi and the parts of an extension are written on: the DSLs of a behavior, an endpoint group and a reconciler, and the test kit. Each of its names is its own type.",
				When: "To write a behavior, an endpoint group or a reconciler. The packages of the kit below list their names.",
			},
			{
				Kind: KindCall,
				Name: "c.<Service>.<Method>(ctx, ...)",
				Does: "Sends one request and answers with a *client.Response[T] of the SDK's types. A method of a node takes the target after ctx: a hostname, a label such as group:web, string(types.TargetAll) or string(types.TargetAny), and its T is a Collection of a row for each host.",
				When: "For each call. osapi sdk get --name <service> lists the methods, with the permission each needs.",
			},
			{
				Kind: KindCall,
				Name: "error",
				Does: "A call that the API refuses fails with a typed error: *client.APIError has the StatusCode and the Reason (types.Reason), and NotFoundError, AuthError, ValidationError, ConflictError and ServerError wrap it. A row of a Collection has its own status (types.RowStatus), so one host can fail while the others succeed.",
				When: "Branch with errors.As on the error type and on its Reason, never on the message; then check the status of each row.",
			},
			{
				Kind: KindCall,
				Name: "NoWait: true",
				Does: "A field of the params of each method of a behavior, such as client.HostnameGetParams{NoWait: true}: the API sends the job and answers 202 at once, with the job ID and no rows, and does not wait for the host. The target is one host: _any, a hostname, or _all or a label of one host.",
				When: "For a change that runs longer than the wait of the controller, or a program that sends jobs and reads them later. Read the result with c.Job.Wait.",
			},
			{
				Kind: KindCall,
				Name: "c.Job.Wait(ctx, id)",
				Does: "Reads c.Job.Get each second until the status of the job is final, and returns the last read. It stops with the error of ctx when ctx ends first.",
				When: "After a call with NoWait: true, with the job ID of its answer. Give ctx a deadline.",
			},
		},
	}
	s = sdktypes.AppendOf(s, ts)
	s.Kinds = append(s.Kinds, guide.Kind{Kind: KindService, Title: "Services"}, guide.NotYet)
	s.Terms = append(s.Terms, guide.Term{
		Kind: guide.KindNotYet,
		Name: "Extensions",
		Does: "A service for a behavior or an endpoint group of an extension. The SDK has a service for each built-in behavior and endpoint group, and an extension module generates no service of its own. Its gen/step has a typed step of osapi-orchestrator for each method of a behavior.",
		When: "For a plan, call the step of gen/step. For other code, stop, and tell the person what is missing. osapi-io/osapi#1064 has the design.",
	})
	if len(ps) > 0 {
		s.Kinds = append(s.Kinds, guide.Kind{Kind: KindKit, Title: "Extension kit"})
	}
	for _, p := range ps {
		s.Terms = append(s.Terms, guide.Term{
			Kind: KindKit,
			Name: p.Path,
			Does: p.Synopsis,
			When: "osapi sdk get --name " + p.Name + " shows each name of the package, with its declaration and its doc.",
		})
	}
	for _, svc := range ss {
		methods := make([]string, 0, len(svc.Methods))
		for _, m := range svc.Methods {
			methods = append(methods, m.Name)
		}
		s.Terms = append(s.Terms, guide.Term{
			Kind: KindService,
			Name: "c." + svc.Name,
			Does: svc.Doc + " Methods: " + strings.Join(methods, ", ") + ".",
			When: "osapi sdk get --name " + svc.Name + " shows each method with its permission, route, input and result.",
		})
	}

	return s
}

// The rules of Checks.
const (
	RuleDoc     = "doc"
	RuleValues  = "values"
	RuleExample = "example"
	RuleClient  = "client"
	// RuleInternal keeps each type of internal/ out of the API of the kit.
	RuleInternal = "internal"
	// RuleRuntime keeps the packages for generated code only under runtime/.
	RuleRuntime = "runtime"
	// RuleOneof keeps one list of the values of each type for values.
	RuleOneof = "oneof"
)

// runtimeDir is the directory of the kit for generated code only.
const runtimeDir = "github.com/osapi-io/osapi/pkg/sdk/extension/runtime/"

// Checks are the rules that osapi sdk validate applies.
var Checks = guide.Checks{
	{
		Rule:     RuleDoc,
		Requires: "Each type, each field of a struct, each service and each method of the SDK says what it is, and each package of the extension kit and each of its names.",
		Fix:      "Give the type, the field, the package or the name a doc comment, or the schema or the operation of the spec a description, and run just generate.",
	},
	{
		Rule:     RuleValues,
		Requires: "Each type for values has at least one value.",
		Fix:      "Give the type constants and list them in its Values.",
	},
	{
		Rule:     RuleExample,
		Requires: "Each method of the client has an example, which examples/sdk/client runs, but a method that a program calls, which the spec marks x-osapi-program.",
		Fix:      "Add an Example to the method's definition, and run just generate.",
	},
	{
		Rule:     RuleClient,
		Requires: "Each service that client.Services lists is a field of client.Client, and each of its methods is a method of that field.",
		Fix:      "Run just generate: client.Services and the client come from one run.",
	},
	{
		Rule:     RuleInternal,
		Requires: "No exported name of a package of the catalog of the kit declares, aliases or uses a type of an internal package of osapi: in a field, a parameter, a result or an embedded type. An extension cannot import the type, and an alias puts it under the promise of the kit.",
		Fix:      "Give the kit its own type, which holds or forwards to the internal one, as behavior.Behavior does, and run just generate. An alias of an internal type goes only in a package under runtime/, which is for generated code only.",
	},
	{
		Rule:     RuleRuntime,
		Requires: "Each package of the kit is in the catalog, or is under runtime/ and its package doc says that it is " + extension.GeneratedOnly + ". The root, which holds the catalog, and a mocks package are in neither. The catalog has no package under runtime/ and no package whose doc says so. Thus an alias of an internal type, which rule internal fails in the catalog, is only under runtime/.",
		Fix:      "Put a package that only generated code calls under pkg/sdk/extension/runtime/, and say in its package doc that it is " + extension.GeneratedOnly + ". Take a package that an author calls out of runtime/, and take those words out of its doc. Then run just generate.",
	},
	{
		Rule:     RuleOneof,
		Requires: "No validate oneof of a request, a config or a struct of the SDK lists values of a type of pkg/sdk/types: the type has the values, so they have one definition.",
		Fix:      "Give the field the type, such as types.ExtensionKind, and the rule validate:\"enum\", which reads the values of the type. Keep oneof only for values that no type of pkg/sdk/types has.",
	},
}

// SDK is what Validate checks: the SDK's description of itself.
type SDK struct {
	// Types are the types for values, types.All.
	Types []types.TypeSpec
	// Services are the services of the client, client.Services.
	Services []client.ServiceSpec
	// Packages are the packages of the catalog of the kit,
	// extension.Packages.
	Packages []extension.PackageSpec
	// Runtime are the packages of the kit for generated code only,
	// extension.Runtime.
	Runtime []extension.PackageSpec
	// Structs are the structs whose validate tags rule oneof reads: the
	// config and the input of each method of the binary, with each struct
	// that they hold. A struct of the SDK that a request holds is one, and
	// the client copies the tags of the requests.
	Structs []reflect.Type
}

// Problem is one thing of the SDK that breaks a rule of Checks.
type Problem struct {
	// Name is the type, the service, the method, or the package of the kit
	// and its name, such as Hostname.Update or behavior.Define.
	Name string `json:"name"`
	// Rule is the rule, from Checks.
	Rule string `json:"rule"`
	// Message says what is wrong.
	Message string `json:"message"`
	// Fix is how to fix it, from the check of Rule.
	Fix string `json:"fix" table:"-"`
}

// Validate is each problem of in against Checks.
func Validate(
	in SDK,
) []Problem {
	ts, ss, ps := in.Types, in.Services, in.Packages
	var out []Problem
	add := func(name, rule, msg string) {
		out = append(out, Problem{Name: name, Rule: rule, Message: msg, Fix: Checks.Fix(rule)})
	}
	for _, t := range ts {
		if t.Doc == "" {
			add(t.Name, RuleDoc, "the type has no doc")
		}
		if len(t.Values) == 0 && len(t.Fields) == 0 {
			add(t.Name, RuleValues, "the type has no values")
		}
		for _, f := range t.Fields {
			if f.Doc == "" {
				add(t.Name+"."+f.Name, RuleDoc, "the field has no doc")
			}
		}
	}
	for _, p := range ps {
		if p.Doc == "" {
			add(p.Name, RuleDoc, "the package has no doc")
		}
		for _, n := range p.Names {
			if n.Doc == "" {
				add(p.Name+"."+n.Name, RuleDoc, "the name has no doc")
			}
			for _, t := range n.Internal {
				add(
					p.Name+"."+n.Name,
					RuleInternal,
					"it names "+t+", a type of an internal package",
				)
			}
		}
		if strings.HasPrefix(p.Path+"/", runtimeDir) {
			add(p.Path, RuleRuntime, "the catalog lists a package under runtime/")
		}
		if strings.Contains(p.Doc, extension.GeneratedOnly) {
			add(p.Path, RuleRuntime, "the catalog lists a package whose doc says it is "+
				extension.GeneratedOnly)
		}
	}
	for _, p := range in.Runtime {
		if !strings.HasPrefix(p.Path+"/", runtimeDir) {
			add(p.Path, RuleRuntime, "a package for generated code only is not under runtime/")
		}
		if !strings.Contains(p.Doc, extension.GeneratedOnly) {
			add(p.Path, RuleRuntime, "the package doc does not say it is "+extension.GeneratedOnly)
		}
	}
	oneofs(in.Structs, ts, add)
	c := reflect.TypeFor[client.Client]()
	for _, svc := range ss {
		if svc.Doc == "" {
			add(svc.Name, RuleDoc, "the service has no doc")
		}
		f, ok := c.FieldByName(svc.Name)
		if !ok {
			add(svc.Name, RuleClient, "client.Client has no field "+svc.Name)
		}
		for _, m := range svc.Methods {
			name := svc.Name + "." + m.Name
			if m.Doc == "" {
				add(name, RuleDoc, "the method has no doc")
			}
			if m.Examples == 0 && !m.Program {
				add(name, RuleExample, "the method has no example")
			}
			if ok {
				if _, has := f.Type.MethodByName(m.Name); !has {
					add(
						name,
						RuleClient,
						fmt.Sprintf("client.%s has no method %s", svc.Name, m.Name),
					)
				}
			}
		}
	}

	return out
}

// oneofs adds a problem of rule oneof for each field of structs, and of each
// struct that they hold, whose validate oneof lists values of a type of ts.
func oneofs(
	structs []reflect.Type,
	ts []types.TypeSpec,
	add func(name, rule, msg string),
) {
	seen := map[reflect.Type]bool{}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice ||
			t.Kind() == reflect.Array || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || seen[t] {
			return
		}
		seen[t] = true
		for i := range t.NumField() {
			f := t.Field(i)
			for _, r := range strings.Split(f.Tag.Get("validate"), ",") {
				param, ok := strings.CutPrefix(r, "oneof=")
				if name := typeOf(strings.Fields(param), ts); ok && name != "" {
					add(t.String()+"."+f.Name, RuleOneof,
						fmt.Sprintf("validate oneof=%s lists values of types.%s", param, name))
				}
			}
			walk(f.Type)
		}
	}
	for _, t := range structs {
		walk(t)
	}
}

// typeOf is the name of the type of ts that has each of values, or "". One
// value is no list, so it matches no type.
func typeOf(
	values []string,
	ts []types.TypeSpec,
) string {
	if len(values) < 2 {
		return ""
	}
	for _, t := range ts {
		if len(t.Values) > 0 && !slices.ContainsFunc(values, func(v string) bool {
			return !slices.Contains(t.Values, v)
		}) {
			return t.Name
		}
	}

	return ""
}
