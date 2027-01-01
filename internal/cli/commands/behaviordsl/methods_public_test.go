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

package behaviordsl_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/verify"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/behaviordsl"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

type okIn struct {
	Key string `json:"key" validate:"required" doc:"The key"`
}

// broken are behaviors whose types have no JSON Schema: bad in has a
// channel for its input, and bad out for its output.
var broken = []*behavior.Behavior{
	{Name: "badin", Methods: []*behavior.Method{
		{Name: "get", In: reflect.TypeFor[chan int](), Out: reflect.TypeFor[okIn]()},
	}},
	{Name: "badout", Methods: []*behavior.Method{
		{Name: "get", In: reflect.TypeFor[okIn](), Out: reflect.TypeFor[chan int]()},
	}},
	{Name: "badexample", Methods: []*behavior.Method{
		{
			Name: "get", In: reflect.TypeFor[okIn](), Out: reflect.TypeFor[okIn](),
			Examples: []behavior.Example{{Doc: "A func", Input: func() {}}},
		},
	}},
}

// privy is a behavior with a declared call that reads a path, a step with a
// secret field, and a group.
var privy = behavior.Define("privy", "Privy", behavior.Node,
	behavior.Root("update-ca-certificates", behavior.NoArgs).Reads("/etc/ca-certificates.conf"),
	behavior.Privileged("set", func(context.Context, any, okIn) (struct{}, error) {
		return struct{}{}, nil
	}).Describe("Set").Arg("key", `[a-z]{1,8}`).Secret(),
	behavior.Groups("systemd-journal"),
)

func (s *MethodsPublicTestSuite) deps() behaviordsl.Deps {
	return behaviordsl.Deps{
		Behaviors: func() []*behavior.Behavior {
			return append(append(behavior.All(), broken...), privy)
		},
		Validate: behavior.Validate,
		Keys:     config.Keys,
		Spec:     func() guide.Spec { return behavior.CurrentSpec() },
		OpenAPI: func(b *behavior.Behavior) (any, error) {
			if b.Name == "hostname" {
				return nil, errors.New("no schema")
			}

			return map[string]any{"openapi": "3.0.0", "info": map[string]any{"title": b.Name}}, nil
		},
		Platform: func() behavior.PlatformName { return behavior.PlatformDebian },
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	behavior.Register(behavior.Define("acme.backup", "Backups", behavior.Node, behavior.API))
	defer behavior.Unregister("acme.backup")

	got, err := behaviordsl.List(context.Background(), s.deps(), behaviordsl.ListInput{})
	s.Require().NoError(err)
	byName := map[string]behaviordsl.Summary{}
	for _, it := range got.Items {
		byName[it.Name] = it
	}
	s.Contains(byName["sysctl"].Methods, "update")
	s.Equal(types.AreaConfig, byName["sysctl"].Area)
	s.True(byName["managedfile"].Internal)
	// A behavior of an extension has its vendor and module@version, and a
	// built-in has none.
	s.Equal("acme github.com/osapi-io/osapi@(devel)", byName["acme.backup"].Source)
	s.Empty(byName["sysctl"].Source)
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		in           behaviordsl.GetInput
		validateFunc func(behaviordsl.GetOutput, error)
	}{
		{
			name: "when the behavior is served, each method has its route, permission and command",
			in:   behaviordsl.GetInput{Name: "sysctl"},
			validateFunc: func(got behaviordsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.True(got.API)
				s.Equal(types.AreaConfig, got.Area)
				s.Equal([]string{"managedfile"}, got.Uses)
				s.NotEmpty(got.Methods[0].Route)
				s.NotEmpty(got.Methods[0].Command)
				s.Equal("sysctl:read", got.Methods[0].Permission)
				s.Contains(got.Types[2].Input, "key*")
				s.Equal("behaviors.sysctl.dir", got.Settings[0].Key)
				s.Contains(got.Telemetry.Recorded, "key (")
			},
		},
		{
			name: "when a method is an action, its permission is the execute verb",
			in:   behaviordsl.GetInput{Name: "power"},
			validateFunc: func(got behaviordsl.GetOutput, err error) {
				s.Require().NoError(err)
				perms := map[string]string{}
				for _, m := range got.Methods {
					perms[m.Name] = m.Permission
				}
				s.Equal("power:execute", perms["reboot"])
			},
		},
		{
			name: "when a method permits as another verb, its permission is that verb",
			in:   behaviordsl.GetInput{Name: "docker"},
			validateFunc: func(got behaviordsl.GetOutput, err error) {
				s.Require().NoError(err)
				perms := map[string]string{}
				for _, m := range got.Methods {
					perms[m.Name] = m.Permission
				}
				s.Equal("docker:execute", perms["start"])
				s.Equal("docker:exec", perms["exec"])
			},
		},
		{
			name: "when the providers run a program as root, the behavior lists it once",
			in:   behaviordsl.GetInput{Name: "service"},
			validateFunc: func(got behaviordsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"systemctl"}, got.Root)
				s.True(got.RootEq)
			},
		},
		{
			name: "when the behavior has privileged steps, it lists their names",
			in:   behaviordsl.GetInput{Name: "certificate"},
			validateFunc: func(got behaviordsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"write", "remove", "update"}, got.Privileged)
				s.True(got.Methods[2].AdminOnly)
				s.False(got.Methods[0].AdminOnly)
			},
		},
		{
			name: "when the behavior is internal, its methods have no route or command",
			in:   behaviordsl.GetInput{Name: "managedfile"},
			validateFunc: func(got behaviordsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.True(got.Internal)
				s.Contains(got.UsedBy, "sysctl")
				s.Empty(got.Methods[0].Route)
				s.Empty(got.Methods[0].Command)
			},
		},
		{
			name: "when no behavior has the name, it says to list them",
			in:   behaviordsl.GetInput{Name: "nosuch"},
			validateFunc: func(_ behaviordsl.GetOutput, err error) {
				s.ErrorContains(err, "osapi dsl behavior list")
			},
		},
		{
			name: "when an input has no schema, it is the error",
			in:   behaviordsl.GetInput{Name: "badin"},
			validateFunc: func(_ behaviordsl.GetOutput, err error) {
				s.ErrorContains(err, "badin get input")
			},
		},
		{
			name: "when an output has no schema, it is the error",
			in:   behaviordsl.GetInput{Name: "badout"},
			validateFunc: func(_ behaviordsl.GetOutput, err error) {
				s.ErrorContains(err, "badout get output")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(behaviordsl.Get(context.Background(), s.deps(), tc.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestMethodGet() {
	tests := []struct {
		name         string
		in           behaviordsl.MethodInput
		validateFunc func(behaviordsl.MethodOutput, error)
	}{
		{
			name: "when the method is served, it has its fields, schemas and examples",
			in:   behaviordsl.MethodInput{Name: "sysctl", Method: "update"},
			validateFunc: func(got behaviordsl.MethodOutput, err error) {
				s.Require().NoError(err)
				s.Equal("PUT", got.HTTPMethod)
				s.NotEmpty(got.Command)
				s.Equal("key", got.Fields[0].Field)
				s.True(got.Fields[0].Required)
				s.NotEmpty(got.Fields[0].Constraints)
				s.Equal("changed", got.Results[1].Field)
				s.NotNil(got.Input)
				s.NotEmpty(got.Examples)
			},
		},
		{
			name: "when an example does not run on a live host, its row says why",
			in:   behaviordsl.MethodInput{Name: "updates", Method: "update"},
			validateFunc: func(got behaviordsl.MethodOutput, err error) {
				s.Require().NoError(err)
				s.Contains(got.Examples[0].NotLive, "a mirror can publish new metadata")
			},
		},
		{
			name: "when the method lists, its output is described by its element",
			in:   behaviordsl.MethodInput{Name: "sysctl", Method: "list"},
			validateFunc: func(got behaviordsl.MethodOutput, err error) {
				s.Require().NoError(err)
				s.Equal("[]Entry", got.OutputType)
				s.Equal("key", got.Results[0].Field)
			},
		},
		{
			name: "when the behavior is internal, the method is not served",
			in:   behaviordsl.MethodInput{Name: "managedfile", Method: "get"},
			validateFunc: func(got behaviordsl.MethodOutput, err error) {
				s.Require().NoError(err)
				s.Empty(got.Route)
				s.Empty(got.Command)
			},
		},
		{
			name: "when the behavior has no such method, it says how to list them",
			in:   behaviordsl.MethodInput{Name: "sysctl", Method: "nosuch"},
			validateFunc: func(_ behaviordsl.MethodOutput, err error) {
				s.ErrorContains(err, "osapi dsl behavior get --name sysctl")
			},
		},
		{
			name: "when no behavior has the name, it is the error",
			in:   behaviordsl.MethodInput{Name: "nosuch", Method: "get"},
			validateFunc: func(_ behaviordsl.MethodOutput, err error) {
				s.ErrorContains(err, "no behavior named")
			},
		},
		{
			name: "when the input has no schema, it is the error",
			in:   behaviordsl.MethodInput{Name: "badin", Method: "get"},
			validateFunc: func(_ behaviordsl.MethodOutput, err error) {
				s.ErrorContains(err, "badin get input")
			},
		},
		{
			name: "when an example does not encode, it is the error",
			in:   behaviordsl.MethodInput{Name: "badexample", Method: "get"},
			validateFunc: func(_ behaviordsl.MethodOutput, err error) {
				s.ErrorContains(err, `badexample get example "A func"`)
			},
		},
		{
			name: "when the output has no schema, it is the error",
			in:   behaviordsl.MethodInput{Name: "badout", Method: "get"},
			validateFunc: func(_ behaviordsl.MethodOutput, err error) {
				s.ErrorContains(err, "badout get output")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(behaviordsl.MethodGet(context.Background(), s.deps(), tc.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestPrivilegesGet() {
	tests := []struct {
		name string
		in   behaviordsl.PrivilegesInput
		// host is the platform of this host; empty is the debian of deps.
		host         behavior.PlatformName
		validateFunc func(behaviordsl.PrivilegesOutput, error)
	}{
		{
			name: "when no platform is given, it is the default, with the steps and relaxes",
			in:   behaviordsl.PrivilegesInput{Name: "sysctl"},
			validateFunc: func(got behaviordsl.PrivilegesOutput, err error) {
				s.Require().NoError(err)
				s.Equal("debian", got.Platform)
				s.True(got.RootEquivalent)
				s.Equal([]string{"ProtectKernelTunables=no"}, got.Relaxes)
				s.Contains(got.Steps[0].Args, "content: data, at most 49152 bytes")
				s.Contains(got.Steps[0].Unit, "NoNewPrivileges=yes")
			},
		},
		{
			name: "when no platform is given on a Mac, it is linux, with the steps",
			in:   behaviordsl.PrivilegesInput{Name: "sysctl"},
			host: "darwin",
			validateFunc: func(got behaviordsl.PrivilegesOutput, err error) {
				s.Require().NoError(err)
				s.Equal("linux", got.Platform)
				s.Require().NotEmpty(got.Steps)
				s.Equal("sysctl write", got.Steps[0].Name)
			},
		},
		{
			name: "when the behavior has a call, a step and a group",
			in:   behaviordsl.PrivilegesInput{Name: "privy", Platform: "debian"},
			validateFunc: func(got behaviordsl.PrivilegesOutput, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Calls, 1)
				s.Equal("update-ca-certificates \"\"", got.Calls[0].Call)
				s.Equal("privy", got.Calls[0].Behavior)
				s.Equal([]string{"/etc/ca-certificates.conf"}, got.Calls[0].Reads)
				s.Contains(got.Calls[0].Unit, "ProtectSystem=strict")
				s.Equal([]string{"key: secret, [a-z]{1,8}"}, got.Steps[0].Args)
				s.False(got.Steps[0].Read)
				s.Equal([]string{"systemd-journal"}, got.Groups)
			},
		},
		{
			name: "when the behavior uses a write step of a required one, it prints the UsesSteps line",
			in:   behaviordsl.PrivilegesInput{Name: "schedule", Platform: "debian"},
			validateFunc: func(got behaviordsl.PrivilegesOutput, err error) {
				s.Require().NoError(err)
				declares := map[string]string{}
				for _, st := range got.Steps {
					declares[st.Name] = st.Declare
				}
				s.Equal(`behavior.UsesSteps(service.Behavior, "write")`, declares["service write"])
			},
		},
		{
			name: "when a step is the behavior's own, it needs no UsesSteps line",
			in:   behaviordsl.PrivilegesInput{Name: "ntp", Platform: "debian"},
			validateFunc: func(got behaviordsl.PrivilegesOutput, err error) {
				s.Require().NoError(err)
				declares := map[string]string{}
				for _, st := range got.Steps {
					declares[st.Name] = st.Declare
				}
				s.Contains(declares, "ntp write")
				s.Empty(declares["ntp write"])
			},
		},
		{
			name: "when a step of a required behavior is a read, it needs no UsesSteps line",
			in:   behaviordsl.PrivilegesInput{Name: "route", Platform: "debian"},
			validateFunc: func(got behaviordsl.PrivilegesOutput, err error) {
				s.Require().NoError(err)
				declares := map[string]string{}
				for _, st := range got.Steps {
					declares[st.Name] = st.Declare
				}
				s.Contains(declares, "netconfig read")
				s.Empty(declares["netconfig read"])
			},
		},
		{
			name: "when there is no such behavior, it says how to list them",
			in:   behaviordsl.PrivilegesInput{Name: "nope"},
			validateFunc: func(_ behaviordsl.PrivilegesOutput, err error) {
				s.ErrorContains(err, "osapi dsl behavior list")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps()
			if tc.host != "" {
				d.Platform = func() behavior.PlatformName { return tc.host }
			}
			tc.validateFunc(behaviordsl.PrivilegesGet(context.Background(), d, tc.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestOpenAPIGet() {
	tests := []struct {
		name string
		in   behaviordsl.GetInput
		// doc, when set, is the spec that OpenAPI builds.
		doc          any
		validateFunc func(behaviordsl.OpenAPIOutput, error)
	}{
		{
			name: "when the spec does not encode, it says so",
			in:   behaviordsl.GetInput{Name: "sysctl"},
			doc:  map[string]any{"bad": func() {}},
			validateFunc: func(_ behaviordsl.OpenAPIOutput, err error) {
				s.ErrorContains(err, "the spec of sysctl does not encode")
			},
		},
		{
			name: "when the behavior is served, it is its part of the spec as YAML",
			in:   behaviordsl.GetInput{Name: "sysctl"},
			validateFunc: func(got behaviordsl.OpenAPIOutput, err error) {
				s.Require().NoError(err)
				s.Equal("sysctl", got.Name)
				s.Contains(got.YAML, "openapi: 3.0.0")
				s.Contains(got.YAML, "title: sysctl")
			},
		},
		{
			name: "when the behavior is internal, it serves no route",
			in:   behaviordsl.GetInput{Name: "managedfile"},
			validateFunc: func(_ behaviordsl.OpenAPIOutput, err error) {
				s.ErrorContains(err, "serves no route")
			},
		},
		{
			name: "when the spec does not build, it says so",
			in:   behaviordsl.GetInput{Name: "hostname"},
			validateFunc: func(_ behaviordsl.OpenAPIOutput, err error) {
				s.ErrorContains(err, "the spec of hostname does not build: no schema")
			},
		},
		{
			name: "when there is no such behavior, it says how to list them",
			in:   behaviordsl.GetInput{Name: "nope"},
			validateFunc: func(_ behaviordsl.OpenAPIOutput, err error) {
				s.ErrorContains(err, "osapi dsl behavior list")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps()
			if tc.doc != nil {
				d.OpenAPI = func(*behavior.Behavior) (any, error) { return tc.doc, nil }
			}
			tc.validateFunc(behaviordsl.OpenAPIGet(context.Background(), d, tc.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestCreate() {
	// The names are never a real behavior's. Create refuses a name that
	// the registry has, so a name that a developer builds, such as motd of
	// the tutorial, would fail this test (osapi-io/osapi#2081).
	root := s.T().TempDir()
	s.Require().NoError(os.WriteFile(filepath.Join(root, "go.mod"),
		[]byte("module github.com/osapi-io/osapi\n\ngo 1.25\n"), 0o644))
	all := filepath.Join(root, "internal", "behaviors", "all")
	s.Require().NoError(os.MkdirAll(all, 0o755))
	s.Require().NoError(os.WriteFile(filepath.Join(all, "all.go"),
		[]byte("// Package all registers every behavior.\npackage all\n\nimport (\n)\n"), 0o644))

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the root is given, the files go there",
			validateFunc: func() {
				got, err := behaviordsl.Create(
					context.Background(),
					s.deps(),
					behaviordsl.CreateInput{
						Name: "scaffoldtesta", Description: "The neighbor table", Path: root,
					},
				)
				s.Require().NoError(err)
				s.NotEmpty(got.Files)
				s.Contains(got.Next[1].Step, "internal/behaviors/scaffoldtesta")
			},
		},
		{
			name: "when no root is given, the files go in the module of the directory",
			validateFunc: func() {
				s.T().Chdir(root)
				got, err := behaviordsl.Create(context.Background(), s.deps(),
					behaviordsl.CreateInput{Name: "scaffoldtestb", Description: "The message"})
				s.Require().NoError(err)
				s.Contains(got.Next[1].Step, "internal/behaviors/scaffoldtestb")
			},
		},
		{
			name: "when the name is not valid, it is an error",
			validateFunc: func() {
				_, err := behaviordsl.Create(context.Background(), s.deps(),
					behaviordsl.CreateInput{Name: "Bad", Description: "x", Path: root})
				s.Error(err)
			},
		},
		{
			name: "when it requires a behavior, the next steps call it",
			validateFunc: func() {
				s.T().Chdir(root)
				got, err := behaviordsl.Create(
					context.Background(),
					s.deps(),
					behaviordsl.CreateInput{
						Name:        "scaffoldtestc",
						Description: "The NTP config",
						Requires:    []string{"managedfile"},
					},
				)
				s.Require().NoError(err)
				s.Contains(got.Next[2].Step, "call managedfile with behavior.Call in "+
					"internal/behaviors/scaffoldtestc/linux.go")
			},
		},
		{
			name: "when it requires a behavior that is not registered, it is an error",
			validateFunc: func() {
				s.T().Chdir(root)
				_, err := behaviordsl.Create(
					context.Background(),
					s.deps(),
					behaviordsl.CreateInput{
						Name: "chrony", Description: "x", Requires: []string{"nosuch"},
					},
				)
				s.ErrorContains(err, `requires "nosuch", which is not a registered behavior`)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodsPublicTestSuite) TestSpec() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "it lists the kinds of a behavior",
			validateFunc: func() {
				got, err := behaviordsl.Spec(
					context.Background(),
					s.deps(),
					behaviordsl.SpecInput{},
				)
				s.Require().NoError(err)
				s.NotEmpty(got.Kinds)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodsPublicTestSuite) TestValidate() {
	tests := []struct {
		name         string
		problems     []behavior.Problem
		validateFunc func(got behaviordsl.ValidateOutput, err error)
	}{
		{
			name: "when no rule breaks, it is valid",
			validateFunc: func(got behaviordsl.ValidateOutput, err error) {
				s.Require().NoError(err)
				s.True(got.Valid)
			},
		},
		{
			name: "when a rule breaks, it fails with the fix of each rule that has one",
			problems: []behavior.Problem{
				{Behavior: "x", Rule: "r", Message: "m", Fix: "f"},
				{Behavior: "y", Rule: "s"},
			},
			validateFunc: func(got behaviordsl.ValidateOutput, err error) {
				s.ErrorIs(err, command.FailedError{})
				s.False(got.Valid)
				s.Equal(map[string]any{"r": "f"}, got.Fixes)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps()
			d.Validate = func() []behavior.Problem { return tc.problems }
			tc.validateFunc(
				behaviordsl.Validate(context.Background(), d, behaviordsl.ValidateInput{}),
			)
		})
	}
}

// banner is a behavior with one read of its own, for verify.
var banner = &behavior.Behavior{
	Name: "banner", CLI: true,
	Platforms: []*behavior.PlatformProvider{{Name: behavior.PlatformLinux}},
	Methods:   []*behavior.Method{{Name: "list", Verb: types.VerbRead}},
}

// nameIn is the input of the update of named, a behavior named hostname
// with a get and an update and no delete, whose example renames the host.
type nameIn struct {
	Name string `json:"name"`
}

var named = &behavior.Behavior{
	Name: "hostname", CLI: true,
	Platforms: []*behavior.PlatformProvider{{Name: behavior.PlatformLinux}},
	Methods: []*behavior.Method{
		{Name: "get", Verb: types.VerbRead},
		{
			Name: "update", Verb: types.VerbWrite, In: reflect.TypeFor[nameIn](),
			Examples: []behavior.Example{{Doc: "A name", Input: nameIn{Name: "web-02"}}},
		},
	},
}

// The command lines of verify against the agent m1, and their answers.
const (
	agentsLine = "client agent list --json"
	bannerLine = "client node banner list --target m1 --json"
	agentsJSON = `{"items":[{"hostname":"web-01","machine_id":"m1","os_info":{"family":"debian"}}]}`
	nameLine   = "client node hostname get --target m1 --json"
	nameJSON   = `{"results":[{"status":"ok","name":"web-01"}]}`
	updateJSON = `{"results":[{"status":"ok","changed":false}]}`
)

func (s *MethodsPublicTestSuite) TestVerify() {
	tests := []struct {
		name         string
		in           behaviordsl.VerifyInput
		answers      map[string]string
		machineID    error
		tracer       error
		records      string
		cancelAt     string
		validateFunc func(got verify.Report, err error, calls []string, spans []sdktrace.ReadOnlySpan)
	}{
		{
			name:    "when each read passes and the policy records nothing, it is valid, with its span",
			in:      behaviordsl.VerifyInput{Name: "banner"},
			answers: map[string]string{agentsLine: agentsJSON, bannerLine: `{"results":[]}`},
			validateFunc: func(got verify.Report, err error, calls []string, spans []sdktrace.ReadOnlySpan) {
				s.Require().NoError(err)
				s.True(got.Valid)
				s.Equal("web-01", got.Target)
				s.Equal(1, got.Examples)
				s.Equal("on this host", got.Records)
				s.Equal([]string{agentsLine, bannerLine}, calls)
				s.Require().Len(spans, 1)
				s.Equal("behavior.verify", spans[0].Name())
				s.Contains(spans[0].Attributes(), attribute.String("osapi.behavior", "banner"))
				s.Contains(spans[0].Attributes(), attribute.Int("osapi.verify.examples", 1))
			},
		},
		{
			name: "when the behavior has a write example, it runs it on the agent of this host, " +
				"with the names of the run, and puts the host back",
			in: behaviordsl.VerifyInput{Name: "hostname"},
			answers: map[string]string{
				agentsLine: agentsJSON, nameLine: nameJSON,
				"client node hostname update --target m1 --json --name": updateJSON,
			},
			validateFunc: func(got verify.Report, err error, calls []string, _ []sdktrace.ReadOnlySpan) {
				s.Require().NoError(err)
				s.Equal(2, got.Examples)
				own := fmt.Sprintf(
					"client node hostname update --target m1 --json --name verify-%d-",
					os.Getpid(),
				)
				s.Require().Len(calls, 7)
				s.True(strings.HasPrefix(calls[3], own))
				s.True(strings.HasSuffix(calls[3], "-web-02"))
				s.Equal("client node hostname update --target m1 --json --name web-01", calls[5])
			},
		},
		{
			name: "when an interrupt comes during the cleanup of an example, the cleanup ends, " +
				"and the run is not valid",
			in: behaviordsl.VerifyInput{Name: "hostname"},
			answers: map[string]string{
				agentsLine: agentsJSON, nameLine: nameJSON,
				"client node hostname update --target m1 --json --name": updateJSON,
			},
			cancelAt: "client node hostname update --target m1 --json --name web-01",
			validateFunc: func(got verify.Report, err error, calls []string, _ []sdktrace.ReadOnlySpan) {
				s.ErrorIs(err, command.FailedError{})
				s.False(got.Valid)
				s.Equal(2, got.Examples)
				s.Require().Len(got.Problems, 1)
				s.Equal(verify.RuleInterrupted, got.Problems[0].Rule)
				s.Equal(nameLine, calls[len(calls)-1])
			},
		},
		{
			name:    "when a read fails, it fails with the report",
			in:      behaviordsl.VerifyInput{Name: "banner"},
			answers: map[string]string{agentsLine: agentsJSON},
			validateFunc: func(got verify.Report, err error, _ []string, spans []sdktrace.ReadOnlySpan) {
				s.ErrorIs(err, command.FailedError{})
				s.False(got.Valid)
				s.Equal(verify.RuleFailed, got.Problems[0].Rule)
				s.Require().Len(spans, 1)
				s.Contains(spans[0].Attributes(), attribute.Int("osapi.verify.problems", 1))
			},
		},
		{
			name:    "when the policy recorded, it fails with the record",
			in:      behaviordsl.VerifyInput{Name: "banner"},
			answers: map[string]string{agentsLine: agentsJSON, bannerLine: `{"results":[]}`},
			records: `apparmor="DENIED" name=/etc/motd`,
			validateFunc: func(got verify.Report, err error, _ []string, _ []sdktrace.ReadOnlySpan) {
				s.ErrorIs(err, command.FailedError{})
				s.Equal(verify.RuleRecorded, got.Problems[0].Rule)
			},
		},
		{
			name: "when no behavior has the name, it is an error",
			in:   behaviordsl.VerifyInput{Name: "nope"},
			validateFunc: func(_ verify.Report, err error, calls []string, _ []sdktrace.ReadOnlySpan) {
				s.ErrorContains(err, `no behavior named "nope"`)
				s.Empty(calls)
			},
		},
		{
			name: "when the behavior has no commands, it is an error",
			in:   behaviordsl.VerifyInput{Name: "managedfile"},
			validateFunc: func(_ verify.Report, err error, calls []string, _ []sdktrace.ReadOnlySpan) {
				s.ErrorContains(err, "managedfile has no commands")
				s.Empty(calls)
			},
		},
		{
			name:      "when the machine ID of this host is not there, it is an error, and the tracer may fail",
			in:        behaviordsl.VerifyInput{Name: "banner"},
			machineID: errors.New("no machine ID"),
			tracer:    errors.New("no exporter"),
			validateFunc: func(_ verify.Report, err error, _ []string, _ []sdktrace.ReadOnlySpan) {
				s.EqualError(err, "read the machine ID of this host: no machine ID")
			},
		},
		{
			name:    "when no agent is on this host, it is an error",
			in:      behaviordsl.VerifyInput{Name: "banner"},
			answers: map[string]string{agentsLine: `{"items":[]}`},
			validateFunc: func(_ verify.Report, err error, _ []string, _ []sdktrace.ReadOnlySpan) {
				s.ErrorContains(
					err,
					"verify runs on the host of an agent: no agent of the controller is m1",
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			spans := tracetest.NewSpanRecorder()
			before := otel.GetTracerProvider()
			defer otel.SetTracerProvider(before)
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var calls []string
			d := s.deps()
			d.Behaviors = func() []*behavior.Behavior {
				return append([]*behavior.Behavior{banner, named}, behavior.All()...)
			}
			// Each line has the answer of the longest key that starts it.
			d.Run = func(_ context.Context, _ string, args ...string) (string, string, int) {
				line := strings.Join(args, " ")
				calls = append(calls, line)
				if line == tc.cancelAt {
					cancel()
				}
				key := ""
				for k := range tc.answers {
					if strings.HasPrefix(line, k) && len(k) > len(key) {
						key = k
					}
				}
				out, ok := tc.answers[key]
				if !ok {
					return "", "no answer", 1
				}

				return out, "", 0
			}
			d.MachineID = func() (string, error) { return "m1", tc.machineID }
			d.Records = func(_ context.Context, since time.Time) ([]verify.Record, string) {
				if tc.records == "" {
					return nil, "on this host"
				}

				return []verify.Record{{At: since.Add(time.Hour), Text: tc.records}}, "on this host"
			}
			d.Tracer = func(context.Context, string) (func(context.Context) error, error) {
				return func(context.Context) error { return nil }, tc.tracer
			}
			got, err := behaviordsl.Verify(ctx, d, tc.in)
			tc.validateFunc(got, err, calls, spans.Ended())
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
