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

package config

import (
	"context"
	"fmt"
	"reflect"

	"github.com/go-playground/validator/v10"

	"github.com/osapi-io/osapi/internal/secret/vault"
	// The nats type of vault, which the check of a vault knows.
	_ "github.com/osapi-io/osapi/internal/secret/vault/natsvault"
)

// vaultsKey is the config key of the vaults.
const vaultsKey = "controller.secrets.vaults"

// vaultProblems are the problems of each vault of specs: two vaults with one
// name, a type that is not registered, a config block that
// its type does not take or whose values break their rules, and a block that
// the check of its type refuses.
func vaultProblems(
	ctx context.Context,
	v *validator.Validate,
	specs []vault.Spec,
) []Problem {
	var problems []Problem
	add := func(i int, suffix string, msg string) {
		problems = append(problems, Problem{
			Rule:    RuleVault,
			Key:     fmt.Sprintf("%s[%d]%s", vaultsKey, i, suffix),
			Message: msg,
		})
	}
	names := map[string]int{}
	for i, spec := range specs {
		if j, ok := names[spec.Name]; ok {
			add(
				i,
				".name",
				fmt.Sprintf("is %q, as vault %d is: each vault needs its own name", spec.Name, j),
			)
		}
		names[spec.Name] = i
		t, err := vault.TypeOf(spec)
		if err != nil {
			add(i, ".type", err.Error())

			continue
		}
		cfg, err := t.Decode(spec)
		if err != nil {
			add(i, ".config", err.Error())

			continue
		}
		if err := v.Struct(cfg); err != nil {
			problems = append(problems, valueProblems(
				ctx, err, RuleVault, t.Config, fmt.Sprintf("%s[%d].config", vaultsKey, i),
			)...)
		}
		for _, err := range t.Check(cfg) {
			add(i, ".config", err.Error())
		}
	}

	return problems
}

// VaultKeys lists the settings of a vault, under controller.secrets.vaults[],
// then the settings of the config block of each registered type, under
// controller.secrets.vaults[].config, with the type in the doc. A table of
// the docs shows them, as it shows the keys of Keys. An environment variable
// does not set one, because a vault is an item of a list.
func VaultKeys() []Key {
	prefix := vaultsKey + "[]"
	keys := walk(reflect.TypeFor[vault.Spec](), prefix, reflect.Value{})
	for _, t := range vault.Types() {
		for _, k := range walk(t.Config, prefix+".config", reflect.Value{}) {
			k.Doc = fmt.Sprintf("Type %s: %s", t.Name, k.Doc)
			keys = append(keys, k)
		}
	}
	for i := range keys {
		keys[i].Env = ""
	}

	return keys
}

// VaultTypeKeys lists the settings of the config block of the vault type t,
// by their names in the block, as Keys lists a key of osapi. A config that
// is not a struct has no keys: osapi dsl vault validate reports it as the
// rule config. osapi dsl vault get shows them.
func VaultTypeKeys(
	t vault.Type,
) []Key {
	if t.Config == nil || t.Config.Kind() != reflect.Struct {
		return nil
	}
	keys := walk(t.Config, "", reflect.New(t.Config).Elem())
	for i := range keys {
		keys[i].Env = ""
	}

	return keys
}
