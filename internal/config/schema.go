// Copyright (c) 2024 John Dewey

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

// Package config provides configuration types and validation for OSAPI.
package config

import (
	"context"
	"reflect"

	"github.com/go-playground/validator/v10"

	"github.com/osapi-io/osapi/internal/validation"
)

// regsiterValidatorsFn function to switch when testing
var registerValidatorsFn = registerValidators

// registerValidators register customer validators.
func registerValidators(
	_ *validator.Validate,
) error {
	// NOTE(retr0h): hook for future validators
	return nil
}

// Validate validates a structs exposed fields.
func Validate(
	c *Config,
) error {
	v := validation.Instance()

	err := registerValidatorsFn(v)
	if err != nil {
		return err
	}

	if err := v.Struct(c); err != nil {
		return broke(
			RuleValue,
			joined(valueProblems(context.Background(), err, RuleValue, reflect.TypeOf(*c), "")),
		)
	}

	if err := broke(RuleURLs, c.natsURLs()); err != nil {
		return err
	}

	return broke(RuleBucket, c.NATS.sharedBucket())
}
