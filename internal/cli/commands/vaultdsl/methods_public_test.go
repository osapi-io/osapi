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

package vaultdsl_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/vaultdsl"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/secret/vault"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

// store is the config block of the types of the tests.
type store struct {
	URL     string `mapstructure:"url"     validate:"required,http_url" doc:"The URL of the store."`
	Token   string `mapstructure:"token"   validate:"required_with=URL" doc:"The reference of the token."`
	Verbose bool   `mapstructure:"verbose"                              doc:"Send each field."`
}

// open is the open of the types of the tests, which opens no vault.
func open(context.Context, vault.Env, vault.Spec, store) (vault.Vault, error) {
	return nil, nil
}

// types are a built-in type and the type of an extension.
var types = []vault.Type{
	vault.Define("plain", "Each secret in the store.", nil, open),
	vault.Define("acme.store", "Each secret in the store of Acme.", nil, open),
}

// deps are the deps of the commands, with problems for each type.
func deps(
	problems []vault.Problem,
) vaultdsl.Deps {
	return vaultdsl.Deps{
		Types: func() []vault.Type { return types },
		Keys:  config.VaultTypeKeys,
		Validate: func(t vault.Type) []vault.Problem {
			var out []vault.Problem
			for _, p := range problems {
				if p.Type == t.Name {
					out = append(out, p)
				}
			}

			return out
		},
		Spec: func() guide.Spec { return vault.DSL },
	}
}

// pkg is the package of the tests, which registers the type of an
// extension.
const pkg = "github.com/osapi-io/osapi/internal/cli/commands/vaultdsl_test"

func (s *MethodsPublicTestSuite) TestList() {
	tests := []struct {
		name string
		// extension registers the type of an extension, whose source the
		// list reads.
		extension    bool
		validateFunc func(vaultdsl.ListOutput, error)
	}{
		{
			name: "when the binary has types, each is an item with what it does",
			validateFunc: func(got vaultdsl.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]vaultdsl.Summary{
					{Name: "plain", Does: "Each secret in the store."},
					{Name: "acme.store", Does: "Each secret in the store of Acme."},
				}, got.Items)
			},
		},
		{
			name:      "when a type is of an extension, its item has its vendor and module@version",
			extension: true,
			validateFunc: func(got vaultdsl.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]vaultdsl.Summary{
					{Name: "plain", Does: "Each secret in the store."},
					{
						Name: "acme.store", Does: "Each secret in the store of Acme.",
						Source: "acme github.com/osapi-io/osapi@(devel)",
					},
				}, got.Items)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.extension {
				vault.RegisterBy(types[1], pkg)
				defer vault.Unregister(types[1].Name)
			}
			got, err := vaultdsl.List(context.Background(), deps(nil), vaultdsl.ListInput{})

			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name string
		in   string
		// types replaces the types of the tests when it is set.
		types        []vault.Type
		validateFunc func(vaultdsl.GetOutput, error)
	}{
		{
			name: "when the type is there, it is each key of its config block",
			in:   "plain",
			validateFunc: func(got vaultdsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal(vaultdsl.GetOutput{
					Name: "plain",
					Does: "Each secret in the store.",
					Keys: []vaultdsl.Key{
						{
							Name: "url", Type: "string", Required: true,
							Validate: "required,http_url", Doc: "The URL of the store.",
						},
						{
							Name: "token", Type: "string", Validate: "required_with=URL",
							Doc: "The reference of the token.",
						},
						{Name: "verbose", Type: "bool", Default: false, Doc: "Send each field."},
					},
				}, got)
			},
		},
		{
			name: "when the config of the type is not a struct, the type has no keys",
			in:   "acme.pointer",
			types: []vault.Type{{
				Name: "acme.pointer", Doc: "Each secret.", Config: reflect.TypeFor[*store](),
			}},
			validateFunc: func(got vaultdsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal(vaultdsl.GetOutput{
					Name: "acme.pointer", Does: "Each secret.", Keys: []vaultdsl.Key{},
				}, got)
			},
		},
		{
			name: "when no type has the name, it is not found",
			in:   "nosuch",
			validateFunc: func(_ vaultdsl.GetOutput, err error) {
				s.ErrorIs(err, vaultdsl.ErrNotFound)
				s.ErrorContains(err, "osapi dsl vault list")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := deps(nil)
			if tc.types != nil {
				d.Types = func() []vault.Type { return tc.types }
			}
			got, err := vaultdsl.Get(context.Background(), d, vaultdsl.GetInput{Name: tc.in})

			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestSpec() {
	tests := []struct {
		name         string
		validateFunc func(vaultdsl.SpecOutput, error)
	}{
		{
			name: "when the spec is read, it is each section of the vault DSL, the last not yet",
			validateFunc: func(got vaultdsl.SpecOutput, err error) {
				s.Require().NoError(err)
				s.Equal(vault.DSL.Sections(), got.Kinds)
				s.Equal(guide.KindNotYet, got.Kinds[len(got.Kinds)-1].Kind)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := vaultdsl.Spec(context.Background(), deps(nil), vaultdsl.SpecInput{})

			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestValidate() {
	tests := []struct {
		name         string
		deps         vaultdsl.Deps
		validateFunc func(vaultdsl.ValidateOutput, error)
	}{
		{
			name: "when each type keeps each rule, it is valid",
			deps: deps(nil),
			validateFunc: func(got vaultdsl.ValidateOutput, err error) {
				s.Require().NoError(err)
				s.Equal(
					vaultdsl.ValidateOutput{Types: 2, Valid: true, Problems: []vault.Problem{}},
					got,
				)
			},
		},
		{
			name: "when each built-in type of the binary is checked, it is valid",
			deps: vaultdsl.Deps{Types: vault.Types, Validate: vault.Validate},
			validateFunc: func(got vaultdsl.ValidateOutput, err error) {
				s.Require().NoError(err)
				s.Equal(
					vaultdsl.ValidateOutput{Types: 1, Valid: true, Problems: []vault.Problem{}},
					got,
				)
			},
		},
		{
			name: "when a type breaks a rule, it is each problem with the fix of its rule, and fails",
			deps: deps([]vault.Problem{{
				Type: "acme.store", Rule: vault.RuleDoc, Message: "no doc", Fix: "Give it one.",
			}}),
			validateFunc: func(got vaultdsl.ValidateOutput, err error) {
				s.ErrorAs(err, &command.FailedError{})
				s.Equal(vaultdsl.ValidateOutput{
					Types: 2,
					Problems: []vault.Problem{
						{
							Type:    "acme.store",
							Rule:    vault.RuleDoc,
							Message: "no doc",
							Fix:     "Give it one.",
						},
					},
					Fixes: map[string]any{vault.RuleDoc: "Give it one."},
				}, got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := vaultdsl.Validate(context.Background(), tc.deps, vaultdsl.ValidateInput{})

			tc.validateFunc(got, err)
		})
	}
}
