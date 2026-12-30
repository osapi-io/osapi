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

package clusterspec

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/go-playground/validator/v10"
	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/validation"
)

// The lookup of the rule cluster_spec, which validation cannot have: it
// cannot import this package.
func init() {
	validation.RegisterLookup(validation.RuleClusterSpec,
		func(ctx context.Context, _ string, fl validator.FieldLevel) (string, error) {
			data, ok := fl.Field().Interface().([]byte)
			if !ok {
				return "the value is not a file", nil
			}
			if _, err := Parse(ctx, data); err != nil {
				return err.Error(), nil
			}

			return "", nil
		})
}

// Parse is the spec in data, YAML or JSON, checked against each rule: the
// tags of its fields and Check. The rule cluster_servers uses the lookup
// that the controller gives it. A spec that breaks a rule, or that has a
// field that the spec does not have, is an error that wraps ErrInvalid.
func Parse(
	ctx context.Context,
	data []byte,
) (Spec, error) {
	s, err := Decode(data)
	if err != nil {
		return Spec{}, err
	}
	if msg, ok := validation.Struct(ctx, s); !ok {
		return Spec{}, fmt.Errorf("%w: %s", ErrInvalid, msg)
	}

	return s, Check(ctx, s)
}

// Decode is the spec in data, YAML or JSON, with no check of its rules, for
// a request whose rule cluster_spec checked them. A file that is not YAML,
// or that has a field that the spec does not have, is an error that wraps
// ErrInvalid.
func Decode(
	data []byte,
) (Spec, error) {
	var doc any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return Spec{}, fmt.Errorf("%w: read the YAML: %w", ErrInvalid, err)
	}
	// JSON has no value for a number such as .nan of YAML.
	b, err := json.Marshal(doc)
	if err != nil {
		return Spec{}, fmt.Errorf("%w: read the values: %w", ErrInvalid, err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var s Spec
	if err := dec.Decode(&s); err != nil {
		return Spec{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	return s, nil
}
