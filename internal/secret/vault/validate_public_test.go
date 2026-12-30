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

package vault_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/secret/vault"
)

type ValidatePublicTestSuite struct {
	suite.Suite
}

func TestValidatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ValidatePublicTestSuite))
}

// open is the open of the types of the tests.
func open(context.Context, vault.Env, vault.Spec, testConfig) (vault.Vault, error) {
	return nil, nil
}

func (s *ValidatePublicTestSuite) TestValidate() {
	type untagged struct {
		Address string `mapstructure:"address"`
		_       string
	}
	tests := []struct {
		name      string
		typ       vault.Type
		wantRules []string
	}{
		{
			name: "when the type has each part, it breaks no rule",
			typ:  vault.Define("acme.store", "Each secret in the store.", nil, open),
		},
		{
			name: "when the type is built in, its name has no dot",
			typ:  vault.Define("nats-kv", "Each secret in the bus.", nil, open),
		},
		{
			name:      "when the name, the sentence and the open are missing, it breaks each rule",
			typ:       vault.Define[testConfig]("Acme.Store", " ", nil, nil),
			wantRules: []string{vault.RuleName, vault.RuleDoc, vault.RuleOpen},
		},
		{
			name:      "when a field of the config has no doc tag, it breaks the config rule",
			typ:       vault.Define[untagged]("acme.store", "Each secret.", nil, nil),
			wantRules: []string{vault.RuleOpen, vault.RuleConfig},
		},
		{
			name:      "when the config is not a struct, it breaks the config rule",
			typ:       vault.Define[string]("acme.store", "Each secret.", nil, nil),
			wantRules: []string{vault.RuleOpen, vault.RuleConfig},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var rules []string
			for _, p := range vault.Validate(tc.typ) {
				s.Equal(tc.typ.Name, p.Type)
				s.NotEmpty(p.Message)
				s.Equal(vault.Checks.Fix(p.Rule), p.Fix)
				rules = append(rules, p.Rule)
			}
			s.Equal(tc.wantRules, rules)
		})
	}
}
